package automation

import (
	"context"
	"fmt"
	"strings"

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

func (c *AutomationController) triggerSwitch(ctx context.Context, decision *SwitchDecision) {
	if c == nil || decision == nil || !decision.ShouldSwitch {
		return
	}
	if !c.isSwitching.CompareAndSwap(false, true) {
		return
	}
	defer c.isSwitching.Store(false)

	err := ExecuteSwitchWithGate(ctx, c.gate, func(gateCtx context.Context) error {
		overview, oerr := c.mgr.SyncAndGetAccountStates(gateCtx)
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

		candidates := make([]CandidateAccount, 0, len(overview.Accounts))
		for idx, acc := range overview.Accounts {
			var q *telemetry.AccountQuotaData
			if c.cache != nil {
				q, _ = c.cache.Get(acc.Email)
			}
			var refreshTok string
			if c.mgr.Store() != nil {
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
		eligible, exclusions := FilterEligibleCandidatesWithTokens(candidates, activeEmail, decision.CoActiveModels)
		SortCandidatesBurnDownWithTier(eligible)
		eligible = preferences.SelectPool(pool, eligible, email)
		if len(eligible) == 0 {
			backupOnCount := countUsableOnTokenBackups(candidates, activeEmail)
			c.enterStandbyWait(activeEmail, modelID, backupOnCount, exclusions)
			return nil
		}

		target := eligible[0]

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
		res, serr := c.mgr.SwitchAccountWithOptions(gateCtx, target.Email, opts)
		if serr != nil {
			c.EmitStatus(StatusError, fmt.Sprintf("Auto-switch to %s failed: %v", target.Email, serr), serr.Error())
			return serr
		}

		if c.retryCoord != nil {
			c.retryCoord.InvalidateSession()
			c.retryCoord.SetCurrentEmail(target.Email)
			c.retryCoord.SetCurrentTier(target.Tier)
		}
		c.clearDiagnosticKey()
		c.requestFreshQuota()
		c.EmitStatus(StatusSwitched, fmt.Sprintf("Switched to %s", target.Email), res)
		return nil
	})
	if err != nil && err != ErrSwitchGateBusy {
		c.EmitStatus(StatusError, err.Error(), nil)
	}
}
