package broker

import (
	"encoding/json"
	"errors"
	"strings"
)

var (
	ErrNoActiveSession    = errors.New("no active codex broker session")
	ErrUnauthorized       = errors.New("broker control request unauthorized")
	ErrNotInitialized     = errors.New("codex app-server not yet initialized")
	ErrBrokerUnavailable  = errors.New("codex broker unavailable")
	ErrFrameTooLarge      = errors.New("jsonl frame exceeds 32 MiB limit")
	ErrRealCodexNotFound  = errors.New("real codex cli binary not found")
	ErrAccountMismatch    = errors.New("codex runtime account email mismatch")
	ErrDesktopExitedEarly = errors.New("codex desktop exited before broker became ready")
	ErrThreadLoadTimeout  = errors.New("timed out waiting for desktop to load thread")
)

const (
	EnvBrokerAddr  = "TCS_CODEX_BROKER_ADDR"
	EnvBrokerToken = "TCS_CODEX_BROKER_TOKEN"
	EnvRealCLI     = "TCS_CODEX_REAL_CLI"
	EnvBrokerMode  = "TCS_CODEX_BROKER_MODE"

	MethodPing             = "broker/ping"
	MethodSnapshot         = "broker/snapshot"
	MethodSubscribeEvents  = "broker/subscribe_events"
	MethodStartTurn        = "broker/start_turn"
	MethodAccountRead      = "broker/account_read"
	MethodWaitThreadLoaded = "broker/wait_thread_loaded"

	SessionMetaVersion = 1
)

type ControlError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ControlRequest struct {
	ID     string          `json:"id"`
	Token  string          `json:"token"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type ControlResponse struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ControlError   `json:"error,omitempty"`
}

type PingResult struct {
	OK          bool   `json:"ok"`
	BrokerPID   int    `json:"broker_pid"`
	CodexPID    int    `json:"codex_pid"`
	CodexHome   string `json:"codex_home"`
	Initialized bool   `json:"initialized"`
}

type SnapshotParams struct {
	ThreadIDs []string `json:"thread_ids,omitempty"`
}

type SnapshotResult struct {
	Threads       map[string]LiveThreadState `json:"threads"`
	LoadedThreads []string                   `json:"loaded_threads,omitempty"`
}

type WaitThreadLoadedParams struct {
	ThreadID  string `json:"thread_id"`
	TimeoutMS int    `json:"timeout_ms"`
}

type WaitThreadLoadedResult struct {
	Loaded bool            `json:"loaded"`
	State  LiveThreadState `json:"state"`
}

type StartTurnParams struct {
	ThreadID       string `json:"thread_id"`
	ExpectedTurnID string `json:"expected_turn_id,omitempty"`
	Prompt         string `json:"prompt"`
}

type StartTurnResult struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	TurnID  string `json:"turn_id,omitempty"`
	Error   string `json:"error,omitempty"`
}

type AccountReadResult struct {
	AccountType        string          `json:"account_type"`
	Email              string          `json:"email"`
	PlanType           string          `json:"plan_type"`
	UserID             string          `json:"user_id"`
	RequiresOpenAIAuth bool            `json:"requires_openai_auth"`
	Raw                json.RawMessage `json:"raw,omitempty"`
}

type BrokerEvent struct {
	Method      string           `json:"method"`
	ThreadID    string           `json:"thread_id,omitempty"`
	TurnID      string           `json:"turn_id,omitempty"`
	Params      json.RawMessage  `json:"params,omitempty"`
	TimestampMS int64            `json:"timestamp_ms"`
	State       *LiveThreadState `json:"state,omitempty"`
}

type controlEventEnvelope struct {
	Event BrokerEvent `json:"event"`
}

type LiveThreadState struct {
	ThreadID              string          `json:"thread_id"`
	DesktopLoaded         bool            `json:"desktop_loaded"`
	RuntimeStatus         string          `json:"runtime_status"`
	ActiveFlags           []string        `json:"active_flags,omitempty"`
	PendingServerRequests []string        `json:"pending_server_requests,omitempty"`
	LatestTurnID          string          `json:"latest_turn_id,omitempty"`
	LatestTurnStatus      string          `json:"latest_turn_status,omitempty"`
	LatestError           json.RawMessage `json:"latest_error,omitempty"`
	WillRetry             bool            `json:"will_retry"`
	LastEventAtMS         int64           `json:"last_event_at_ms"`
}

// IsWaitingForUser reports whether the thread is currently blocked on user input or approval.
func (s LiveThreadState) IsWaitingForUser() bool {
	if len(s.PendingServerRequests) > 0 {
		return true
	}
	for _, flag := range s.ActiveFlags {
		switch strings.TrimSpace(flag) {
		case "waitingOnUserInput", "waitingOnApproval":
			return true
		}
	}
	return false
}

// Clone returns a deep copy of LiveThreadState.
func (s LiveThreadState) Clone() LiveThreadState {
	out := s
	if len(s.ActiveFlags) > 0 {
		out.ActiveFlags = make([]string, len(s.ActiveFlags))
		copy(out.ActiveFlags, s.ActiveFlags)
	}
	if len(s.PendingServerRequests) > 0 {
		out.PendingServerRequests = make([]string, len(s.PendingServerRequests))
		copy(out.PendingServerRequests, s.PendingServerRequests)
	}
	if len(s.LatestError) > 0 {
		out.LatestError = make(json.RawMessage, len(s.LatestError))
		copy(out.LatestError, s.LatestError)
	}
	return out
}
