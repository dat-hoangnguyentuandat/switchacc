package telemetry

import (
	"errors"
	"fmt"
	"time"
)

const (
	SourceWhamUsageCurrent = "wham_usage_current"
)

type RefreshSource string

const (
	RefreshSourceAuto         RefreshSource = "auto"
	RefreshSourceManual       RefreshSource = "manual"
	RefreshSourceManualSingle RefreshSource = "manual_single"
)

type CodexQuotaData struct {
	ResetCredits *ResetCreditsData `json:"reset_credits,omitempty"`
	Epoch        uint64            `json:"-"`
	Source       string            `json:"source"`
	AccountID    string            `json:"account_id,omitempty"`
	Generation   string            `json:"generation,omitempty"`
	RequestedAt  time.Time         `json:"requested_at"`
	SourceAsOf   time.Time         `json:"source_as_of,omitempty"`
	ServerDate   time.Time         `json:"server_date,omitempty"`
	ErrorCode    string            `json:"error_code,omitempty"`
	Email        string            `json:"email"`
	PlanType     string            `json:"plan_type"`
	Fraction5h   float64           `json:"fraction_5h"`
	Reset5h      time.Time         `json:"reset_5h"`
	FractionWeek float64           `json:"fraction_week"`
	ResetWeek    time.Time         `json:"reset_week"`
	IsWeeklyOnly bool              `json:"is_weekly_only"`
	HasData      bool              `json:"has_data"`
	IsError      bool              `json:"is_error"`
	ErrorMessage string            `json:"error_message"`
	FetchedAt    time.Time         `json:"fetched_at"`
}

func (d *CodexQuotaData) Clone() *CodexQuotaData {
	if d == nil {
		return nil
	}
	cp := *d
	cp.ResetCredits = d.ResetCredits.Clone()
	return &cp
}

type UsageWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds int64    `json:"limit_window_seconds"`
	ResetAfterSeconds  *int64   `json:"reset_after_seconds"`
	ResetAt            *int64   `json:"reset_at"`
}

type UsageRateLimit struct {
	Allowed         bool         `json:"allowed"`
	LimitReached    bool         `json:"limit_reached"`
	PrimaryWindow   *UsageWindow `json:"primary_window"`
	SecondaryWindow *UsageWindow `json:"secondary_window"`
}

type CodexUsageResponse struct {
	DataAsOf  string          `json:"data_as_of"`
	Email     string          `json:"email"`
	AccountID string          `json:"account_id"`
	PlanType  string          `json:"plan_type"`
	RateLimit *UsageRateLimit `json:"rate_limit"`
}

type QuotaError struct {
	Code    string
	Status  int
	RetryAt time.Time
	Message string
}

func (e *QuotaError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Status > 0 && e.Status != 200 {
		return fmt.Sprintf("quota HTTP %d", e.Status)
	}
	return e.Code
}

type AccountResult struct {
	Email   string
	Outcome string
	Reason  string
	Data    *CodexQuotaData
}

type RefreshRequest struct {
	ID     uint64
	Source RefreshSource
	Email  string
}

type RefreshReceipt struct {
	ID       uint64
	Accepted bool
	Reason   string
	RetryAt  time.Time
}

type RefreshProgress struct {
	Request   RefreshRequest
	Processed int
	Total     int
	Account   AccountResult
}

type RefreshResult struct {
	Request       RefreshRequest
	StartedAt     time.Time
	CompletedAt   time.Time
	Total         int
	Succeeded     int
	Failed        int
	Skipped       int
	Canceled      int
	NotAttempted  int
	Accounts      []AccountResult
	Err           error
	SaveErr       error
	PruneErr      error
	CooldownUntil time.Time
}

func (r RefreshResult) Outcome() string {
	if r.Err != nil && (errors.Is(r.Err, errCanceled) || r.Canceled > 0 && r.Succeeded == 0) {
		return "canceled"
	}
	if r.Total == 0 && r.Err == nil {
		return "empty"
	}
	if r.Succeeded == 0 && (r.Failed > 0 || r.Err != nil) {
		return "failed"
	}
	if r.Failed > 0 || r.NotAttempted > 0 || r.Canceled > 0 || r.Err != nil {
		return "partial"
	}
	return "success"
}

var errCanceled = errors.New("canceled")
