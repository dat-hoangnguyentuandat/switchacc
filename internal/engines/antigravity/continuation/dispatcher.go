package continuation

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/connector"
)

// Service orchestrates capturing active conversation snapshots and dispatching post-switch continuations.
type Service struct {
	mu               sync.RWMutex
	lastSwitchAt     time.Time
	ConversationsDir string
	SummariesDbPath  string
	OutputDir        string
	Sleeper          func(context.Context, time.Duration) error
	CaptureFunc      func(CaptureRequest) (string, []ActiveThread, error)
	DispatchFunc     func(context.Context, *connector.Client, []ActiveThread, string) (*ContinuationSummary, error)
}

// NewService creates a continuation Service with default paths.
func NewService() *Service {
	return &Service{
		OutputDir: GetDefaultHistoryDir(),
		Sleeper:   defaultSleep,
	}
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// LastSwitchAt returns the timestamp of the last recorded account switch completion.
func (s *Service) LastSwitchAt() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastSwitchAt
}

// RecordSwitchCompleted updates the last switch timestamp.
func (s *Service) RecordSwitchCompleted(at time.Time) {
	if s == nil {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	s.mu.Lock()
	s.lastSwitchAt = at
	s.mu.Unlock()
}

// CaptureSnapshot captures a snapshot of currently active conversation threads.
func (s *Service) CaptureSnapshot(req CaptureRequest) (string, []ActiveThread, error) {
	if req.ConversationsDir == "" && s != nil {
		req.ConversationsDir = s.ConversationsDir
	}
	if req.SummariesDbPath == "" && s != nil {
		req.SummariesDbPath = s.SummariesDbPath
	}
	if req.OutputDir == "" && s != nil {
		req.OutputDir = s.OutputDir
	}
	if req.NotBefore.IsZero() && s != nil {
		req.NotBefore = s.LastSwitchAt()
	}
	if s != nil && s.CaptureFunc != nil {
		return s.CaptureFunc(req)
	}
	return CaptureSnapshot(req)
}

// Dispatch loads trajectories and sends continuation messages or empty-items retries for threads.
func (s *Service) Dispatch(ctx context.Context, client *connector.Client, threads []ActiveThread, fallbackPrompt string) (*ContinuationSummary, error) {
	if s != nil && s.DispatchFunc != nil {
		return s.DispatchFunc(ctx, client, threads, fallbackPrompt)
	}
	summary := &ContinuationSummary{
		TotalThreads: len(threads),
	}
	if client == nil || len(threads) == 0 {
		return summary, nil
	}
	sleepFn := defaultSleep
	if s != nil && s.Sleeper != nil {
		sleepFn = s.Sleeper
	}
	for _, th := range threads {
		if ctx.Err() != nil {
			summary.Errors = append(summary.Errors, ctx.Err().Error())
			summary.FailedCount++
			break
		}
		_ = client.LoadTrajectory(ctx, th.ThreadID)
		_ = sleepFn(ctx, 150*time.Millisecond)
		modelID := th.EffectiveModelID()
		var err error
		if strings.TrimSpace(fallbackPrompt) != "" {
			payload := connector.SendCascadeMessagePayload{
				CascadeID: th.ThreadID,
				Items:     []connector.CascadeMessageItem{{Text: strings.TrimSpace(fallbackPrompt)}},
			}
			if modelID != "" {
				payload.CascadeConfig = connector.CascadeConfig{
					PlannerConfig: connector.PlannerConfig{
						PlanModel:      modelID,
						RequestedModel: map[string]string{"model": modelID},
					},
				}
			}
			err = client.SendUserCascadeMessage(ctx, payload)
		} else {
			err = client.SendEmptyItemsRetry(ctx, th.ThreadID, modelID)
		}
		if err != nil {
			summary.FailedCount++
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", th.ThreadID, err))
			continue
		}
		summary.SuccessCount++
		summary.SuccessThreads = append(summary.SuccessThreads, th.ThreadID)
		if th.IsMainPane {
			_ = client.SmartFocusConversation(ctx, th.ThreadID)
		}
	}
	return summary, nil
}

// PruneHistory prunes old continuation snapshot files in OutputDir.
func (s *Service) PruneHistory(maxKeep int) {
	dir := GetDefaultHistoryDir()
	if s != nil && strings.TrimSpace(s.OutputDir) != "" {
		dir = s.OutputDir
	}
	PruneHistory(dir, maxKeep)
}
