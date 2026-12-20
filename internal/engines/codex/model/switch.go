package model

import (
	"context"
	"encoding/json"
	"time"
)

type SwitchSource string

const (
	SwitchSourceManual SwitchSource = "manual"
	SwitchSourceAuto   SwitchSource = "auto"
)

type RestartMode string

const (
	RestartModeNone    RestartMode = "none"
	RestartModeRestart RestartMode = "restart"
	RestartModeLaunch  RestartMode = "launch"
	RestartModeBroker  RestartMode = "broker"
)

type DesktopPaths struct {
	CodexHome     string
	AuthPath      string
	CatalogDBPath string
	HistoryDBPath string
}

type SessionHint struct {
	ThreadID string
	TurnID   string
}

type CaptureRequest struct {
	CapturedAtMS   int64
	DesktopRunning bool
	QuotaHints     []SessionHint
}

type SessionCandidate struct {
	ThreadID         string
	LatestTurnID     string
	LatestTurnStatus string
	LatestError      json.RawMessage
	LastEventAtMS    int64
	ActivityBasis    string
}

type SessionTarget struct {
	ThreadID         string `json:"thread_id"`
	TurnID           string `json:"turn_id"`
	LastActivityAtMS int64  `json:"last_activity_at_ms"`
	ActivityBasis    string `json:"activity_basis"`
	Reason           string `json:"reason"`
}

type SessionSnapshot struct {
	CapturedAtMS  int64           `json:"captured_at_ms"`
	WindowStartMS int64           `json:"window_start_ms"`
	Targets       []SessionTarget `json:"targets"`
}

type PreparedTarget struct {
	Email          string
	AccountID      string
	Revision       uint64
	Generation     string
	Fingerprint    string
	Noop           bool
	DesktopRunning bool
}

type RestartInfo struct {
	PID            int
	IssuedAt       time.Time
	Mode           RestartMode
	BrokerAttached bool
	LaunchMethod   string
	BrokerWarning  string
}

type CredentialSwitchResult struct {
	Noop                bool
	CredentialInstalled bool
	Restart             RestartInfo
}

type SendResult struct {
	ThreadID string
	Outcome  string
	Stage    string
	Error    string
}

type DispatchReport struct {
	Total     int
	Sent      int
	Skipped   int
	Failed    int
	Cancelled int
	Results   []SendResult
}

type SwitchProgress struct {
	OperationID string
	Stage       string
	TargetEmail string
	ThreadID    string
	Total       int
	Processed   int
	Sent        int
	Failed      int
}

type SwitchRequest struct {
	Source          SwitchSource
	CandidateEmails []string
	QuotaHints      []SessionHint
}

type SwitchResult struct {
	OperationID         string
	TargetEmail         string
	Noop                bool
	CredentialInstalled bool
	Snapshot            *SessionSnapshot
	Dispatch            DispatchReport
	BrokerWarning       string
}

type CandidateRejection struct {
	Email   string
	Code    string
	Message string
}

type SwitchError struct {
	Scope       string
	Code        string
	Stage       string
	TargetEmail string
	Cause       error
	Rejections  []CandidateRejection
}

func (e *SwitchError) Error() string {
	if e.Cause != nil {
		return e.Scope + "/" + e.Code + " (" + e.Stage + "): " + e.Cause.Error()
	}
	return e.Scope + "/" + e.Code + " (" + e.Stage + ")"
}

func (e *SwitchError) Unwrap() error {
	return e.Cause
}

type Switcher interface {
	IsBusy() bool
	Run(ctx context.Context, req SwitchRequest) (SwitchResult, error)
}
