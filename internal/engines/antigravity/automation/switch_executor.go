package automation

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/platform/paths"

	"switchacc/internal/core/preferences"
	"switchacc/internal/engines/antigravity/manager"
	"switchacc/internal/engines/antigravity/telemetry"
)

// TriggerSwitchForConversation requests an immediate reactive account switch for a specific conversation and model.
func (c *AutomationController) TriggerSwitchForConversation(ctx context.Context, convID, modelID, reason string) {
	if c == nil || !c.enabled.Load() {
		return
	}
	resolved := c.resolveModelByID(ctx, modelID)
	if resolved.ModelID == "" {
		resolved = c.resolveModel(ctx)
	}
	decision := &SwitchDecision{
		ShouldSwitch:          true,
		Reason:                reason,
		TriggerConversationID: strings.TrimSpace(convID),
		TriggerModelID:        resolved.ModelID,
	}
	c.triggerSwitch(ctx, decision)
}

func (c *AutomationController) triggerSwitch(ctx context.Context, decision *SwitchDecision) error {
	if c == nil || !c.enabled.Load() || decision == nil || !decision.ShouldSwitch {
		return nil
	}
	if c.IsBusy() {
		return ErrSwitchGateBusy
	}
	if !c.isSwitching.CompareAndSwap(false, true) {
		return ErrSwitchGateBusy
	}
	defer c.isSwitching.Store(false)

	err := ExecuteSwitchWithGate(ctx, c.gate, func(gateCtx context.Context) error {
		overview, oerr := c.accountOverview(gateCtx)
		if oerr != nil || overview == nil {
			return oerr
		}
		activeEmail := strings.ToLower(strings.TrimSpace(overview.ActiveEmail))
		if activeEmail == "" {
			activeEmail = strings.ToLower(strings.TrimSpace(decision.ActiveEmail))
		}

		modelID := strings.TrimSpace(decision.TriggerModelID)
		var alias, label string
		if modelID != "" {
			rm := c.resolveModelByID(gateCtx, modelID)
			alias = rm.Alias
			label = rm.Label
		} else {
			rm := c.resolveModel(gateCtx)
			modelID = rm.ModelID
			alias = rm.Alias
			label = rm.Label
		}

		// Include conversations discovered after the decision was made.
		coModels := append([]string(nil), decision.CoActiveModels...)
		if threads, err := c.scanActiveThreads(gateCtx); err == nil {
			for _, thread := range threads {
				coModels = append(coModels, thread.EffectiveModelID())
			}
		}
		seenModels := map[string]bool{strings.ToLower(strings.TrimSpace(modelID)): true}
		coActive := make([]string, 0, len(coModels))
		for _, m := range coModels {
			m = strings.TrimSpace(m)
			key := strings.ToLower(m)
			if key != "" && !seenModels[key] {
				seenModels[key] = true
				coActive = append(coActive, m)
			}
		}

		candidates := make([]CandidateAccount, 0, len(overview.Accounts))
		for idx, acc := range overview.Accounts {
			var q *telemetry.AccountQuotaData
			if c.cache != nil {
				q, _ = c.cache.Get(acc.Email)
			}
			var refreshTok string
			if c.mgr != nil && c.mgr.Store() != nil {
				if tok, terr := c.mgr.Store().GetAccount(acc.Email); terr == nil && tok != nil {
					refreshTok = tok.RefreshToken
				}
			}
			candidates = append(candidates, BuildCandidateAccount(
				acc.Email,
				idx,
				acc.Status,
				acc.HasToken,
				refreshTok,
				q,
				modelID,
				alias,
				label,
			))
		}

		var pool preferences.AccountPool
		if c.AccountPool != nil {
			pool = c.AccountPool()
		}
		email := func(a CandidateAccount) string { return a.Email }
		candidates = preferences.SelectPool(pool, candidates, email)
		eligible, exclusions := FilterEligibleCandidatesWithTokens(candidates, activeEmail, coActive)
		SortCandidatesBurnDownWithTier(eligible, c.resolveActiveAccountTier(activeEmail))
		eligible = preferences.SelectPool(pool, eligible, email)
		if len(eligible) == 0 {
			pending := *decision
			pending.ActiveEmail = activeEmail
			c.mu.Lock()
			c.pendingDecision = &pending
			c.mu.Unlock()
			backupOnCount := countUsableOnTokenBackups(candidates, activeEmail)
			if backupOnCount > 0 {
				c.enterStandbyWait(activeEmail, modelID, backupOnCount, exclusions)
			} else {
				c.enterSafetyStop("no_backup_accounts", exclusions)
			}
			return nil
		}

		for _, target := range eligible {
			if gateCtx.Err() != nil {
				return gateCtx.Err()
			}
			if !c.enabled.Load() {
				return nil
			}

			fresh, preflightErr := c.preflightAccount(gateCtx, target.Email)
			if preflightErr != nil || !isCandidateEligibleForModel(fresh, modelID, alias, label) {
				c.EmitStatus(StatusEvaluating, fmt.Sprintf("Skipping %s after quota preflight", target.Email), preflightErr)
				continue
			}
			coEligible := true
			for _, coModel := range coActive {
				if !isCandidateEligibleForModel(fresh, coModel, "", "") {
					coEligible = false
					break
				}
			}
			if !coEligible {
				continue
			}
			if !c.enabled.Load() {
				return nil
			}
			if fresh.Tier != "" {
				target.Tier = fresh.Tier
			}
			c.EmitStatus(StatusSwitching, fmt.Sprintf("Auto-switching from %s to %s (%s)", activeEmail, target.Email, decision.Reason), decision)

			var hints []string
			if decision.TriggerConversationID != "" {
				hints = append(hints, decision.TriggerConversationID)
			}
			opts := manager.SwitchOptions{
				InterruptedHints: hints,
				TimelineDir:      c.resolveTimelineDir(),
				IsFreeAccount:    telemetry.NormalizeTier(target.Tier) == telemetry.TierFree,
			}
			baseline := continuation.SnapshotMaxCLIStepIndices(filepath.Join(paths.AntigravityCLIDataDir(), "conversations"))
			res, serr := c.switchAccount(gateCtx, target.Email, opts)
			if serr != nil {
				c.EmitStatus(StatusError, fmt.Sprintf("Auto-switch to %s failed: %v", target.Email, serr), serr.Error())
				if res != nil && res.CredentialSwitched {
					if c.retryCoord != nil {
						c.retryCoord.InvalidateSession()
						c.retryCoord.SetCurrentEmail(target.Email)
						c.retryCoord.SetCurrentTier(target.Tier)
					}
					c.requestFreshQuota()
					return serr
				}
				// A failed switch may already have changed credentials. Re-read live
				// identity before another attempt so a partially completed swap is visible.
				current, err := c.accountOverview(gateCtx)
				if err != nil || current == nil {
					return serr
				}
				if !strings.EqualFold(current.ActiveEmail, activeEmail) {
					return serr
				}
				continue
			}

			c.mu.Lock()
			c.pendingDecision = nil
			c.mu.Unlock()
			if c.retryCoord != nil {
				c.retryCoord.InvalidateSession()
				c.retryCoord.SetCurrentEmail(target.Email)
				c.retryCoord.SetCurrentTier(target.Tier)
			}
			c.clearDiagnosticKey()
			c.requestFreshQuota()
			c.EmitStatus(StatusSwitched, fmt.Sprintf("Switched to %s", target.Email), res)
			if res != nil && res.ContinuationSummary != nil && (res.ContinuationSummary.FailedCount > 0 || len(res.ContinuationSummary.Errors) > 0) {
				c.EmitStatus(StatusError, "Account switched, but some conversations could not resume", res.ContinuationSummary)
			}
			c.observeCLIContinuation(res, baseline)
			return nil
		}
		pending := *decision
		pending.ActiveEmail = activeEmail
		c.mu.Lock()
		c.pendingDecision = &pending
		c.mu.Unlock()
		c.enterStandbyWait(activeEmail, modelID, countUsableOnTokenBackups(candidates, activeEmail), exclusions)
		return nil
	})
	if err != nil && err != ErrSwitchGateBusy {
		c.EmitStatus(StatusError, err.Error(), nil)
	}
	return err
}
func (c *AutomationController) preflightAccount(ctx context.Context, email string) (*telemetry.AccountQuotaData, error) {
	if c.preflightFn != nil {
		return c.preflightFn(ctx, email)
	}
	if c.pool == nil {
		return nil, errors.New("quota preflight unavailable")
	}
	return c.pool.PollAccount(ctx, email)
}
