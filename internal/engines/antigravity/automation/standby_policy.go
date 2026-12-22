package automation

import (
	"fmt"
	"strings"

	"switchacc/internal/engines/antigravity/store"
	"switchacc/internal/engines/antigravity/telemetry"
)

func countUsableOnTokenBackups(candidates []CandidateAccount, activeEmail string) int {
	activeNorm := strings.ToLower(strings.TrimSpace(activeEmail))
	count := 0
	for _, c := range candidates {
		email := strings.ToLower(strings.TrimSpace(c.Email))
		if email == "" || email == activeNorm {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(c.Status), store.AccountStatusOff) {
			continue
		}
		if !c.TokenValid {
			continue
		}
		if c.RawQuota != nil && (c.RawQuota.TosBlocked || c.RawQuota.IsForbidden) {
			continue
		}
		count++
	}
	return count
}

func hasUsableStep1StandbyExclusion(exclusions []CandidateExclusion) bool {
	for _, ex := range exclusions {
		if ex.Criterion == 4 || ex.Criterion == 5 {
			return true
		}
	}
	return false
}

func hasHealthyTelemetryBaseline(quota *telemetry.AccountQuotaData) bool {
	if quota == nil {
		return false
	}
	return !quota.LastUpdated.IsZero() && (len(quota.RawBuckets) > 0 || len(quota.Models) > 0)
}

func buildStandbyReason(activeEmail, activeModelID string, backupOnCount int, exclusions []CandidateExclusion) (code string, msg string) {
	if backupOnCount == 0 {
		return "no_backup_accounts", fmt.Sprintf("No enabled backup accounts with valid tokens available for %s", activeModelID)
	}
	if hasUsableStep1StandbyExclusion(exclusions) {
		return "all_backups_depleted", fmt.Sprintf("All %d backup accounts are currently depleted or ineligible for %s", backupOnCount, activeModelID)
	}
	return "standby_wait", fmt.Sprintf("Waiting for eligible backup account for %s (active: %s)", activeModelID, activeEmail)
}

func (c *AutomationController) enterStandbyWait(activeEmail, activeModelID string, backupOnCount int, exclusions []CandidateExclusion) {
	code, msg := buildStandbyReason(activeEmail, activeModelID, backupOnCount, exclusions)
	details := StandbyDetails{
		ActiveEmail:        activeEmail,
		ActiveModelID:      activeModelID,
		StandbyReasonCode:  code,
		BackupOnTokenCount: backupOnCount,
		Exclusions:         exclusions,
	}
	c.recordDiagnosticTimeline("standby:"+code+":"+activeEmail, "automation_standby", msg, map[string]any{
		"active_email": activeEmail,
		"active_model": activeModelID,
		"reason_code":  code,
		"backup_count": backupOnCount,
	})
	c.EmitStatus(StatusStandby, msg, details)
}

func (c *AutomationController) enterSafetyStop(reason string, details any) {
	c.mu.Lock()
	c.pendingDecision = nil
	c.mu.Unlock()
	c.SetEnabled(false)
	c.recordDiagnosticTimeline("safety_stop:"+reason, "automation_safety_stop", reason, map[string]any{
		"reason": reason,
	})
	c.EmitStatus(StatusSafetyStop, reason, details)
}
