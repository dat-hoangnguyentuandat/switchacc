package continuation

import (
	"strings"
	"time"
)

// ActiveThread describes a conversation thread eligible for post-switch continuation.
type ActiveThread struct {
	ThreadID   string `json:"thread_id"`
	Project    string `json:"project"`
	IsMainPane bool   `json:"is_main_pane"`
	Model      string `json:"model,omitempty"`
	ModelSlug  string `json:"model_slug,omitempty"`
	ModelLabel string `json:"model_label,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// EffectiveModelID returns the best non-empty model identifier for this thread.
func (t ActiveThread) EffectiveModelID() string {
	if s := strings.TrimSpace(t.Model); s != "" {
		return s
	}
	if s := strings.TrimSpace(t.ModelSlug); s != "" {
		return s
	}
	return strings.TrimSpace(t.ModelLabel)
}

// ActiveThreadsSnapshot is the JSON schema written to continuation history snapshots.
type ActiveThreadsSnapshot struct {
	Timestamp     string         `json:"timestamp"`
	ActiveThreads []ActiveThread `json:"active_threads"`
}

// CaptureRequest configures how active continuation targets are discovered and snapshotted.
type CaptureRequest struct {
	ConversationsDir string
	SummariesDbPath  string
	OutputDir        string
	Now              time.Time
	NotBefore        time.Time
	InterruptedHints []string
	IsFreeAccount    bool
}

// ContinuationSummary summarizes the outcome of dispatching continuation retries across threads.
type ContinuationSummary struct {
	TotalThreads   int      `json:"total_threads"`
	SuccessCount   int      `json:"success_count"`
	FailedCount    int      `json:"failed_count"`
	SuccessThreads []string `json:"success_threads"`
	Errors         []string `json:"errors"`
}
