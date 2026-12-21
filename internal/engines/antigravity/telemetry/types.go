package telemetry

import (
	"encoding/json"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/model"
)

const (
	QuotaStatusHealthy      = "healthy"
	QuotaStatusDepleted     = "depleted"
	QuotaStatusError        = "error"
	QuotaStatusUnauthorized = "unauthorized"
	QuotaStatusForbidden    = "forbidden"
	QuotaStatusTosBlocked   = "tos_blocked"
	QuotaStatusDisabled     = "disabled"
	QuotaStatusUnknown      = "unknown"
)

// CreditInfo describes a Cloud Code credit balance returned by loadCodeAssist.
type CreditInfo struct {
	CreditType                string `json:"credit_type"`
	CreditAmount              string `json:"credit_amount,omitempty"`
	MinimumCreditAmountForUse string `json:"minimum_credit_amount_for_use,omitempty"`
}

// CloudCodeContext holds Cloud Code project and TOS context for an account.
type CloudCodeContext struct {
	ProjectID  string
	IsGcpTos   bool
	AuthMethod string
	Unified    bool
}

// AccountTokenInfo bundles an account's email, refresh token, status, and TokenData for polling.
type AccountTokenInfo struct {
	Email        string
	RefreshToken string
	Status       string
	TokenData    *model.TokenData
}

// ModelQuotaBucket tracks remaining fraction and reset times for a model family (Claude or Gemini).
type ModelQuotaBucket struct {
	ModelID            string    `json:"model_id"`
	RemainingFraction  float64   `json:"remaining_fraction"`
	RemainingAmount    int64     `json:"remaining_amount,omitempty"`
	ResetTime          time.Time `json:"reset_time"`
	TokenType          string    `json:"token_type,omitempty"`
	FiveHourKnown      bool      `json:"five_hour_known,omitempty"`
	WeeklyKnown        bool      `json:"weekly_known,omitempty"`
	FiveHourFraction   float64   `json:"five_hour_fraction"`
	WeeklyFraction     float64   `json:"weekly_fraction"`
	FiveHourReset      time.Time `json:"five_hour_reset,omitempty"`
	WeeklyReset        time.Time `json:"weekly_reset,omitempty"`
	Disabled           bool      `json:"disabled,omitempty"`
	FiveHourDisabled   bool      `json:"five_hour_disabled,omitempty"`
	WeeklyDisabled     bool      `json:"weekly_disabled,omitempty"`
	Proto3ZeroInferred bool      `json:"proto3_zero_inferred,omitempty"`
}

// Presence is independent of the value: a reported zero is a real limit.
func (b ModelQuotaBucket) HasFiveHour() bool {
	return b.FiveHourKnown || !b.FiveHourReset.IsZero() || b.FiveHourFraction > 0 || b.FiveHourDisabled
}
func (b ModelQuotaBucket) HasWeekly() bool {
	return b.WeeklyKnown || !b.WeeklyReset.IsZero() || b.WeeklyFraction > 0 || b.WeeklyDisabled
}

// UnmarshalJSON decodes a cached quota bucket.
func (b *ModelQuotaBucket) UnmarshalJSON(data []byte) error {
	type Alias ModelQuotaBucket
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*b = ModelQuotaBucket(aux)
	return nil
}

// ModelQuotaItem represents an individual model entry from fetchAvailableModels or quota summary.
type ModelQuotaItem struct {
	Name               string   `json:"name"`
	DisplayName        string   `json:"display_name,omitempty"`
	Percentage         int      `json:"percentage"`
	RemainingFraction  *float64 `json:"remaining_fraction,omitempty"`
	ResetTime          string   `json:"reset_time"`
	SupportsImages     bool     `json:"supports_images,omitempty"`
	ThinkingBudget     int      `json:"thinking_budget,omitempty"`
	Recommended        bool     `json:"recommended,omitempty"`
	MaxTokens          int      `json:"max_tokens,omitempty"`
	MaxOutputTokens    int      `json:"max_output_tokens,omitempty"`
	IsQuotaExhausted   bool     `json:"is_quota_exhausted,omitempty"`
	QuotaInfoMissing   bool     `json:"quota_info_missing,omitempty"`
	Proto3ZeroInferred bool     `json:"proto3_zero_inferred,omitempty"`
}

// EffectiveFraction returns the remaining fraction in [0, 1] for this model item.
func (m ModelQuotaItem) EffectiveFraction() float64 {
	if m.IsQuotaExhausted {
		return 0
	}
	if m.RemainingFraction != nil {
		f := *m.RemainingFraction
		if f < 0 {
			return 0
		}
		if f > 1 {
			return 1
		}
		return f
	}
	if m.Percentage <= 0 {
		return 0
	}
	if m.Percentage >= 100 {
		return 1
	}
	return float64(m.Percentage) / 100.0
}

// AccountQuotaData is the complete quota snapshot for a single Antigravity account.
type AccountQuotaData struct {
	Email             string                      `json:"email"`
	Tier              string                      `json:"tier,omitempty"`
	Claude            ModelQuotaBucket            `json:"claude"`
	Gemini            ModelQuotaBucket            `json:"gemini"`
	RawBuckets        []ModelQuotaBucket          `json:"raw_buckets,omitempty"`
	ExtensionBuckets  map[string]ModelQuotaBucket `json:"extension_buckets,omitempty"`
	Models            []ModelQuotaItem            `json:"models,omitempty"`
	ProjectID         string                      `json:"project_id,omitempty"`
	IsGcpTos          bool                        `json:"is_gcp_tos,omitempty"`
	Credits           []CreditInfo                `json:"credits,omitempty"`
	IsForbidden       bool                        `json:"is_forbidden,omitempty"`
	QuotaError        *QuotaFetchError            `json:"quota_error,omitempty"`
	ValidationURL     string                      `json:"validation_url,omitempty"`
	TosBlocked        bool                        `json:"tos_blocked,omitempty"`
	TosBlockSource    string                      `json:"tos_block_source,omitempty"`
	TosReason         string                      `json:"tos_reason,omitempty"`
	QuotaLevel        string                      `json:"quota_level,omitempty"`
	QuotaSummaryStale bool                        `json:"quota_summary_stale,omitempty"`
	QuotaSummaryError string                      `json:"quota_summary_error,omitempty"`
	ResetTime         time.Time                   `json:"reset_time"`
	Status            string                      `json:"status"`
	ErrorMessage      string                      `json:"error_message,omitempty"`
	LastUpdated       time.Time                   `json:"last_updated"`
}

// UnmarshalJSON decodes AccountQuotaData and normalizes fields.
func (a *AccountQuotaData) UnmarshalJSON(data []byte) error {
	type Alias AccountQuotaData
	var aux Alias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*a = AccountQuotaData(aux)
	a.Email = strings.TrimSpace(strings.ToLower(a.Email))
	if a.Tier != "" {
		a.Tier = NormalizeTier(a.Tier)
	}
	a.ProjectID = model.SanitizeCloudCodeProjectID(a.ProjectID)
	if a.ExtensionBuckets != nil {
		a.ExtensionBuckets = sanitizeExtensionBuckets(a.ExtensionBuckets)
	}
	return nil
}
