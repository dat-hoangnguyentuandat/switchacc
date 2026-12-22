package automation

import (
	"time"

	"switchacc/internal/engines/antigravity/telemetry"
)

// StatusCode categorizes status events emitted by AutomationController.
type StatusCode string

const (
	StatusIdle         StatusCode = "idle"
	StatusEvaluating   StatusCode = "evaluating"
	StatusSwitching    StatusCode = "switching"
	StatusSwitched     StatusCode = "switched"
	StatusStandby      StatusCode = "standby"
	StatusSafetyStop   StatusCode = "safety_stop"
	StatusRetrying     StatusCode = "retrying"
	StatusRetrySuccess StatusCode = "retry_success"
	StatusRetryFailed  StatusCode = "retry_failed"
	StatusTosBlocked   StatusCode = "tos_blocked"
	StatusError        StatusCode = "error"
)

// StatusEvent is emitted over AutomationController's status channel.
type StatusEvent struct {
	Code      StatusCode `json:"code"`
	Message   string     `json:"message"`
	Timestamp time.Time  `json:"timestamp"`
	Details   any        `json:"details,omitempty"`
}

// QuotaCategory identifies which quota pool a model belongs to.
type QuotaCategory string

const (
	QuotaCategoryClaude    QuotaCategory = "claude"
	QuotaCategoryGemini    QuotaCategory = "gemini"
	QuotaCategoryExtension QuotaCategory = "extension"
	QuotaCategoryUnknown   QuotaCategory = "unknown"
)

// QuotaState summarizes the health of a quota bucket.
type QuotaState string

const (
	QuotaStatePristine QuotaState = "Pristine"
	QuotaStateHealthy  QuotaState = "Healthy"
	QuotaStateLow      QuotaState = "Low"
	QuotaStateDepleted QuotaState = "Depleted"
	QuotaStateDisabled QuotaState = "Disabled"
	QuotaStateUnknown  QuotaState = "Unknown"
)

// EntitlementStatus indicates whether an account is entitled to use a given model.
type EntitlementStatus string

const (
	EntitlementSupported   EntitlementStatus = "supported"
	EntitlementUnsupported EntitlementStatus = "unsupported"
	EntitlementUnknown     EntitlementStatus = "unknown"
)

// CycleStatus describes the state of a 5-hour or weekly quota cycle.
type CycleStatus string

const (
	CycleStatusHealthy       CycleStatus = "healthy"
	CycleStatusLow           CycleStatus = "low"
	CycleStatusDepleted      CycleStatus = "depleted"
	CycleStatusDisabled      CycleStatus = "disabled"
	CycleStatusUnknown       CycleStatus = "unknown"
	CycleStatusNotApplicable CycleStatus = "not_applicable"
)

// ModelQuotaEvaluation is the detailed quota and entitlement evaluation for an account+model pair.
type ModelQuotaEvaluation struct {
	AccountEmail     string            `json:"account_email"`
	Category         QuotaCategory     `json:"category"`
	ModelID          string            `json:"model_id"`
	ModelLabel       string            `json:"model_label,omitempty"`
	State            QuotaState        `json:"state"`
	Entitlement      EntitlementStatus `json:"entitlement,omitempty"`
	FiveHourStatus   CycleStatus       `json:"five_hour_status,omitempty"`
	WeeklyStatus     CycleStatus       `json:"weekly_status,omitempty"`
	ReasonCode       string            `json:"reason_code,omitempty"`
	FiveHourFraction float64           `json:"five_hour_fraction"`
	FiveHourDisabled bool              `json:"five_hour_disabled"`
	FiveHourReset    time.Time         `json:"five_hour_reset,omitempty"`
	WeeklyFraction   float64           `json:"weekly_fraction"`
	WeeklyDisabled   bool              `json:"weekly_disabled"`
	WeeklyReset      time.Time         `json:"weekly_reset,omitempty"`
	CanonicalReset   time.Time         `json:"canonical_reset,omitempty"`
	ShouldSwitch     bool              `json:"should_switch"`
	IsEligible       bool              `json:"is_eligible"`
	Reason           string            `json:"reason,omitempty"`
}

// SwitchDecision captures whether AutomationController should execute a switch.
type SwitchDecision struct {
	ShouldSwitch          bool                 `json:"should_switch"`
	Reason                string               `json:"reason"`
	ActiveEmail           string               `json:"active_email"`
	TriggerConversationID string               `json:"trigger_conversation_id,omitempty"`
	TriggerModelID        string               `json:"trigger_model_id,omitempty"`
	CoActiveModels        []string             `json:"co_active_models,omitempty"`
	Evaluation            ModelQuotaEvaluation `json:"evaluation"`
}

// CandidateAccount represents a backup account evaluated for switching.
type CandidateAccount struct {
	Email        string                      `json:"email"`
	Index        int                         `json:"index"`
	Status       string                      `json:"status"`
	TokenValid   bool                        `json:"token_valid"`
	RefreshToken string                      `json:"-"`
	HasFreshPoll bool                        `json:"has_fresh_poll"`
	Evaluation   ModelQuotaEvaluation        `json:"evaluation"`
	RawQuota     *telemetry.AccountQuotaData `json:"raw_quota,omitempty"`
	Tier         string                      `json:"tier,omitempty"`
}

// CandidateExclusion records why a backup account was excluded from switch selection.
type CandidateExclusion struct {
	Email     string `json:"email"`
	Criterion int    `json:"criterion"`
	Reason    string `json:"reason"`
}

// StandbyDetails describes why the controller entered standby mode.
type StandbyDetails struct {
	ActiveEmail        string               `json:"active_email"`
	ActiveModelID      string               `json:"active_model_id"`
	StandbyReasonCode  string               `json:"standby_reason_code"`
	BackupOnTokenCount int                  `json:"backup_on_token_count"`
	Exclusions         []CandidateExclusion `json:"exclusions,omitempty"`
}

// EvaluateCycleTruthTable derives combined QuotaState, ShouldSwitch, IsEligible, and reason code from 5h and weekly cycle statuses.
func EvaluateCycleTruthTable(fiveHour, weekly CycleStatus) (state QuotaState, shouldSwitch bool, isEligible bool, reasonCode string) {
	if fiveHour == CycleStatusDisabled || weekly == CycleStatusDisabled {
		return QuotaStateDisabled, true, false, "cycle_disabled"
	}
	if fiveHour == CycleStatusDepleted || weekly == CycleStatusDepleted {
		if weekly == CycleStatusDepleted {
			return QuotaStateDepleted, true, false, "weekly_depleted"
		}
		return QuotaStateDepleted, true, false, "five_hour_depleted"
	}
	if weekly == CycleStatusUnknown || weekly == "" {
		return QuotaStateUnknown, false, false, "weekly_unknown_hold"
	}
	if fiveHour == CycleStatusUnknown || fiveHour == "" {
		return QuotaStateUnknown, false, false, "five_hour_unknown_hold"
	}
	if fiveHour == CycleStatusLow || weekly == CycleStatusLow {
		return QuotaStateLow, false, true, "cycle_low"
	}
	if fiveHour == CycleStatusHealthy || weekly == CycleStatusHealthy {
		return QuotaStateHealthy, false, true, "cycle_healthy"
	}
	return QuotaStateUnknown, false, false, "no_applicable_window"
}
