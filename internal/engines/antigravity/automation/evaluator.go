package automation

import (
	"context"
	"errors"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/telemetry"
)

func isCandidateEligibleForModel(quota *telemetry.AccountQuotaData, modelID, alias, label string) bool {
	if quota == nil || isPermanentAuthError(quota) {
		return false
	}
	eval := EvaluateAccountQuotaWithAlias(quota, modelID, alias, label)
	return eval.IsEligible && !eval.ShouldSwitch
}

func isPermanentAuthError(quota *telemetry.AccountQuotaData) bool {
	if quota == nil {
		return false
	}
	if quota.TosBlocked || quota.IsForbidden {
		return true
	}
	if quota.Status == telemetry.QuotaStatusUnauthorized || quota.Status == telemetry.QuotaStatusForbidden || quota.Status == telemetry.QuotaStatusTosBlocked {
		return true
	}
	return quota.QuotaError != nil && (quota.QuotaError.Code == 401 || quota.QuotaError.Code == 403)
}

func (c *AutomationController) resolveActiveAccountTier(activeEmail string) string {
	if c == nil || c.cache == nil || strings.TrimSpace(activeEmail) == "" {
		return ""
	}
	if q, ok := c.cache.Get(activeEmail); ok && q != nil {
		return telemetry.NormalizeTier(q.Tier)
	}
	return ""
}

// OnTelemetryUpdate evaluates proactive switch triggers whenever fresh telemetry arrives.
func (c *AutomationController) OnTelemetryUpdate(results []*telemetry.AccountQuotaData) {
	if c == nil || !c.enabled.Load() || c.manualSwitch.Load() {
		return
	}
	_ = results
	go func() {
		ctx := c.monitorContext()
		evaluationCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		c.mu.Lock()
		pending := c.pendingDecision
		c.mu.Unlock()
		if pending != nil {
			overview, err := c.accountOverview(evaluationCtx)
			if err != nil || overview == nil {
				return
			}
			if strings.EqualFold(overview.ActiveEmail, pending.ActiveEmail) {
				cancel()
				c.switchWithRetry(ctx, pending)
				return
			}
			c.mu.Lock()
			if c.pendingDecision == pending {
				c.pendingDecision = nil
			}
			c.mu.Unlock()
		}
		decision, err := c.EvaluateProactiveTrigger(evaluationCtx)
		cancel()
		if err != nil || decision == nil || !decision.ShouldSwitch {
			return
		}
		c.switchWithRetry(ctx, decision)
	}()
}

// EvaluateProactiveTrigger checks the active account's quota for the active model and decides whether to switch.
func (c *AutomationController) EvaluateProactiveTrigger(ctx context.Context) (*SwitchDecision, error) {
	if c == nil || c.mgr == nil {
		return nil, nil
	}
	if !c.evaluating.CompareAndSwap(false, true) {
		return nil, nil
	}
	defer c.evaluating.Store(false)

	overview, err := c.accountOverview(ctx)
	if err != nil || overview == nil || strings.TrimSpace(overview.ActiveEmail) == "" {
		return nil, err
	}
	activeEmail := strings.ToLower(strings.TrimSpace(overview.ActiveEmail))
	if c.retryCoord != nil {
		c.retryCoord.SetCurrentEmail(activeEmail)
		c.retryCoord.SetCurrentTier(c.resolveActiveAccountTier(activeEmail))
	}

	primary, coActive := c.collectActiveModels(ctx)
	if primary.ModelID == "" {
		return &SwitchDecision{ShouldSwitch: false, ActiveEmail: activeEmail, Reason: "no_active_model"}, nil
	}
	if c.retryCoord != nil {
		c.retryCoord.SetModelName(primary.ModelID)
	}

	var activeQuota *telemetry.AccountQuotaData
	if c.cache != nil {
		activeQuota, _ = c.cache.Get(activeEmail)
	}
	if activeQuota == nil && c.pool != nil {
		activeQuota, _ = c.pool.PollActiveToken(ctx, activeEmail, c.mgr.ActiveQuotaToken(activeEmail))
	}
	if activeQuota == nil {
		return &SwitchDecision{ShouldSwitch: false, ActiveEmail: activeEmail, Reason: "no_telemetry"}, nil
	}

	if isPermanentAuthError(activeQuota) {
		return &SwitchDecision{
			ShouldSwitch:   true,
			Reason:         "permanent_auth_or_tos_error",
			ActiveEmail:    activeEmail,
			TriggerModelID: primary.ModelID,
			CoActiveModels: coActive,
		}, nil
	}

	if activeQuota.QuotaSummaryStale || activeQuota.Status == telemetry.QuotaStatusDisabled || activeQuota.Status == telemetry.QuotaStatusError {
		return &SwitchDecision{ActiveEmail: activeEmail, Reason: "no_fresh_telemetry"}, nil
	}
	eval := EvaluateAccountQuotaWithAlias(activeQuota, primary.ModelID, primary.Alias, primary.Label)
	decision := &SwitchDecision{
		ShouldSwitch:   eval.ShouldSwitch,
		Reason:         eval.ReasonCode,
		ActiveEmail:    activeEmail,
		TriggerModelID: primary.ModelID,
		CoActiveModels: coActive,
		Evaluation:     eval,
	}
	return decision, nil
}

// Retry contention with the switch gate, without retrying a completed mutation.
func (c *AutomationController) switchWithRetry(ctx context.Context, decision *SwitchDecision) {
	delay := c.switchRetryDelay
	if delay <= 0 {
		delay = 2 * time.Second
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if !c.enabled.Load() || ctx.Err() != nil || c.manualSwitch.Load() {
			return
		}
		err := c.triggerSwitch(ctx, decision)
		if !errors.Is(err, ErrSwitchGateBusy) || attempt == 3 {
			return
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
