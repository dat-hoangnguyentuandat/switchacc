package automation

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"switchacc/internal/engines/antigravity/connector"
)

type dbFile struct {
	id    string
	mtime time.Time
}

type subscription struct {
	cancel     context.CancelFunc
	generation uint64
}

type recovery struct {
	attempts  int
	execution string
	step      string
	started   bool
	awaiting  bool
	sentAt    time.Time
	switching bool
	cancel    context.CancelFunc
	ctx       context.Context
}

// RetryCoordinator monitors live agent state streams and CLI step databases for transient/quota errors and triggers retries or switches.
type RetryCoordinator struct {
	clientProvider    func(context.Context) (*connector.Client, error)
	conversationsFn   func(context.Context) ([]string, error)
	modelResolverFn   func(string) string
	onSwitchNeeded    func(context.Context, string)
	onSwitchWithModel func(context.Context, string, string, string)
	onStatusEvent     func(StatusCode, string, any)
	onTosDetected     func(string, string)
	onTurnCompleted   func(string)
	sendGuard         func(context.Context, func() error) error
	sleeper           func(context.Context, time.Duration) error
	awaitTimeout      time.Duration
	rescanInterval    time.Duration
	mu                sync.Mutex
	recoveries        map[string]*recovery
	failedAttempts    map[string]int
	seenEvents        map[string]bool
	seenCLISteps      map[string]int
	activeStreams     map[string]*subscription
	stoppedStreams    map[string]bool
	preSwitchSkip     map[string]bool
	cliDataDir        string
	lastSwitchAtFn    func() time.Time
	cliRunningFn      func() bool
	modelCacheFn      func(string, string, string)
	activeModelName   string
	currentEmail      string
	currentTier       string
	freeChecker       func(string) bool
	generation        uint64
	ctx               context.Context
	cancel            context.CancelFunc
	running           atomic.Bool
}

// NewRetryCoordinator creates a RetryCoordinator with sensible defaults.
func NewRetryCoordinator(
	clientProvider func(context.Context) (*connector.Client, error),
	onSwitchNeeded func(context.Context, string),
	onStatusEvent func(StatusCode, string, any),
) *RetryCoordinator {
	return &RetryCoordinator{
		clientProvider: clientProvider,
		onSwitchNeeded: onSwitchNeeded,
		onStatusEvent:  onStatusEvent,
		awaitTimeout:   25 * time.Second,
		rescanInterval: 4 * time.Second,
		recoveries:     make(map[string]*recovery),
		failedAttempts: make(map[string]int),
		seenEvents:     make(map[string]bool),
		seenCLISteps:   make(map[string]int),
		activeStreams:  make(map[string]*subscription),
		stoppedStreams: make(map[string]bool),
		preSwitchSkip:  make(map[string]bool),
	}
}

func (r *RetryCoordinator) SetSwitchWithModelHandler(fn func(context.Context, string, string, string)) {
	r.mu.Lock()
	r.onSwitchWithModel = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetTosDetectedHandler(fn func(string, string)) {
	r.mu.Lock()
	r.onTosDetected = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetTurnCompletedHandler(fn func(string)) {
	r.mu.Lock()
	r.onTurnCompleted = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetSendGuard(fn func(context.Context, func() error) error) {
	r.mu.Lock()
	r.sendGuard = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetModelName(modelName string) {
	r.mu.Lock()
	r.activeModelName = strings.TrimSpace(modelName)
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetCurrentEmail(email string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.currentEmail = strings.ToLower(strings.TrimSpace(email))
}

func (r *RetryCoordinator) SetCurrentTier(tier string) {
	r.mu.Lock()
	r.currentTier = strings.TrimSpace(tier)
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetAccountFreeChecker(fn func(string) bool) {
	r.mu.Lock()
	r.freeChecker = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetCLIRunningChecker(fn func() bool) {
	r.mu.Lock()
	r.cliRunningFn = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetLastSwitchTimeProvider(fn func() time.Time) {
	r.mu.Lock()
	r.lastSwitchAtFn = fn
	r.mu.Unlock()
}

func (r *RetryCoordinator) SetModelCacheHook(fn func(string, string, string)) {
	r.mu.Lock()
	r.modelCacheFn = fn
	r.mu.Unlock()
}

// IsRecovering reports whether any conversation currently has an active retry recovery in flight.
func (r *RetryCoordinator) IsRecovering() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.recoveries) > 0
}

// Reset clears tracked retries, seen events, and active streams.
func (r *RetryCoordinator) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.invalidateLocked()
}

// InvalidateSession cancels active streams and advances the session generation after a switch.
func (r *RetryCoordinator) InvalidateSession() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.invalidateLocked()
}

func (r *RetryCoordinator) invalidateLocked() {
	r.generation++
	for id, sub := range r.activeStreams {
		if sub != nil && sub.cancel != nil {
			sub.cancel()
		}
		delete(r.activeStreams, id)
	}
	for id, rec := range r.recoveries {
		if rec != nil && rec.cancel != nil {
			rec.cancel()
		}
		delete(r.recoveries, id)
	}
	r.failedAttempts = make(map[string]int)
	r.seenEvents = make(map[string]bool)
	r.stoppedStreams = make(map[string]bool)
	r.freezeCLIStepWatermarksLocked()
}

func (r *RetryCoordinator) defaultScanConversations(ctx context.Context) ([]string, error) {
	_ = ctx
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil, nil
	}
	convDir := filepath.Join(home, ".gemini", "antigravity", "conversations")
	entries, err := os.ReadDir(convDir)
	if err != nil {
		return nil, nil
	}
	cutoff := time.Now().Add(-30 * time.Minute)
	var files []dbFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}
		info, ierr := entry.Info()
		if ierr != nil || info.ModTime().Before(cutoff) {
			continue
		}
		files = append(files, dbFile{
			id:    strings.TrimSuffix(entry.Name(), ".db"),
			mtime: info.ModTime(),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].mtime.After(files[j].mtime)
	})
	if len(files) > 5 {
		files = files[:5]
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.id)
	}
	return out, nil
}

// Start begins background conversation rescanning and stream monitoring.
func (r *RetryCoordinator) Start(parentCtx context.Context) {
	if r == nil || !r.running.CompareAndSwap(false, true) {
		return
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	r.mu.Lock()
	r.ctx = ctx
	r.cancel = cancel
	r.freezeCLIStepWatermarksLocked()
	interval := r.rescanInterval
	if interval <= 0 {
		interval = 4 * time.Second
	}
	r.mu.Unlock()

	go func() {
		defer r.running.Store(false)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			r.RescanConversations(ctx)
			r.scanCLIQuotaFailures(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// Stop halts background monitoring and closes all active streams.
func (r *RetryCoordinator) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.invalidateLocked()
}

// RescanConversations subscribes to newly active desktop conversations.
func (r *RetryCoordinator) RescanConversations(ctx context.Context) {
	scanFn := r.defaultScanConversations
	if r.conversationsFn != nil {
		scanFn = r.conversationsFn
	}
	ids, err := scanFn(ctx)
	if err != nil || len(ids) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		if _, active := r.activeStreams[id]; active {
			continue
		}
		if r.stoppedStreams[id] {
			continue
		}
		r.subscribeLocked(ctx, id)
	}
}

func (r *RetryCoordinator) subscribeLocked(parentCtx context.Context, convID string) {
	subCtx, cancel := context.WithCancel(parentCtx)
	gen := r.generation
	r.activeStreams[convID] = &subscription{cancel: cancel, generation: gen}

	go func() {
		defer func() {
			r.mu.Lock()
			if cur, ok := r.activeStreams[convID]; ok && cur.generation == gen {
				delete(r.activeStreams, convID)
			}
			r.mu.Unlock()
			cancel()
		}()

		if r.clientProvider == nil {
			return
		}
		client, err := r.clientProvider(subCtx)
		if err != nil || client == nil {
			return
		}
		_ = client.StreamAgentStateUpdates(subCtx, convID, func(upd *connector.AgentStateUpdate) bool {
			r.HandleAgentStateUpdate(subCtx, convID, upd)
			return subCtx.Err() == nil
		})
	}()
}

func (r *RetryCoordinator) invokeSwitch(ctx context.Context, convID, modelID, reason string) {
	r.mu.Lock()
	withModel := r.onSwitchWithModel
	simple := r.onSwitchNeeded
	if modelID == "" {
		modelID = r.activeModelName
	}
	r.mu.Unlock()

	if withModel != nil {
		withModel(ctx, convID, modelID, reason)
		return
	}
	if simple != nil {
		simple(ctx, reason)
	}
}

// HandleAgentStateUpdate processes a streamed AgentStateUpdate and triggers retry or account switch on quota/TOS errors.
func (r *RetryCoordinator) HandleAgentStateUpdate(ctx context.Context, convID string, upd *connector.AgentStateUpdate) {
	if upd == nil {
		return
	}
	if upd.IsSuccessfulCompletion() {
		r.mu.Lock()
		delete(r.recoveries, convID)
		delete(r.failedAttempts, convID)
		cb := r.onTurnCompleted
		r.mu.Unlock()
		if cb != nil {
			cb(convID)
		}
		return
	}
	if !upd.IsTerminalError() {
		return
	}
	sev := upd.AccountErrorSeverity()
	reason := string(sev)
	if upd.LastStepError != nil && upd.LastStepError.Message != "" {
		reason = upd.LastStepError.Message
	}

	if upd.IsTOSViolation() {
		r.mu.Lock()
		tosCb := r.onTosDetected
		r.mu.Unlock()
		if tosCb != nil {
			tosCb(convID, reason)
		}
	}

	if sev == connector.ErrorSeverityQuota || sev == connector.ErrorSeverityTOSViolation || sev == connector.ErrorSeverityAuth {
		modelID := r.resolveConversationModel(convID)
		r.invokeSwitch(ctx, convID, modelID, reason)
	}
}
