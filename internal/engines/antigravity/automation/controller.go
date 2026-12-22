package automation

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"switchacc/internal/core/preferences"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/manager"
	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/engines/antigravity/telemetry"
)

// AutomationController orchestrates proactive quota monitoring, reactive error recovery, and automated account switching.
type AutomationController struct {
	pendingDecision   *SwitchDecision
	preflightFn       func(context.Context, string) (*telemetry.AccountQuotaData, error)
	switchRetryDelay  time.Duration
	AccountPool       func() preferences.AccountPool
	enabled           atomic.Bool
	isSwitching       atomic.Bool
	statusChan        chan StatusEvent
	mgr               *manager.AccountManager
	pool              *telemetry.TelemetryPool
	cache             *telemetry.QuotaCache
	retryCoord        *RetryCoordinator
	gate              *SwitchGate
	overviewFn        func(context.Context) (*manager.AccountOverview, error)
	switchFn          func(context.Context, string, manager.SwitchOptions) (*manager.SwitchResult, error)
	clientFinder      func(context.Context) (*connector.Client, error)
	activeThreadsFn   func(context.Context) ([]reloader.ActiveThread, error)
	pbtxtPath         string
	cliDataDir        string
	activeModelID     string
	activeModelAlias  string
	activeModelLbl    string
	discoveredTokens  []string
	modelCatalog      map[string]connector.ClientModelConfig
	timelineDir       string
	lastDiagKey       string
	evaluating        atomic.Bool
	manualSwitch      atomic.Bool
	retrySending      atomic.Int32
	monitorMu         sync.Mutex
	retrySendMu       sync.Mutex
	refreshNow        func()
	onTosStateChanged func(string, bool)
	ctx               context.Context
	cancel            context.CancelFunc
	running           atomic.Bool
	mu                sync.Mutex
}

// NewAutomationController constructs an AutomationController wired to mgr, pool, and cache.
func NewAutomationController(mgr *manager.AccountManager, pool *telemetry.TelemetryPool, cache *telemetry.QuotaCache) *AutomationController {
	c := &AutomationController{
		statusChan:   make(chan StatusEvent, 64),
		mgr:          mgr,
		pool:         pool,
		cache:        cache,
		gate:         NewSwitchGate(""),
		modelCatalog: make(map[string]connector.ClientModelConfig),
	}
	rc := NewRetryCoordinator(
		func(ctx context.Context) (*connector.Client, error) { return c.findClient(ctx) },
		func(ctx context.Context, reason string) { c.TriggerSwitchForConversation(ctx, "", "", reason) },
		func(code StatusCode, msg string, details any) { c.EmitStatus(code, msg, details) },
	)
	rc.SetSwitchWithModelHandler(func(ctx context.Context, convID, modelID, reason string) {
		c.TriggerSwitchForConversation(ctx, convID, modelID, reason)
	})
	rc.SetTosDetectedHandler(func(convID, reason string) {
		if email := c.resolveActiveEmailForTos(); email != "" {
			if c.mgr != nil && c.mgr.Store() != nil {
				_ = c.mgr.Store().SetAccountTosState(email, "runtime_stream", reason)
			}
			c.notifyTosStateChanged(email, true)
		}
		_ = convID
	})
	rc.SetCLIRunningChecker(func() bool {
		return c.mgr != nil && c.mgr.HasRunningCLI()
	})
	rc.SetModelCacheHook(func(modelID, alias, label string) {
		c.cacheResolvedModel(modelID, alias, label)
	})
	rc.SetLastSwitchTimeProvider(func() time.Time {
		if c.mgr != nil && c.mgr.ContinuationService() != nil {
			return c.mgr.ContinuationService().LastSwitchAt()
		}
		return time.Time{}
	})
	rc.SetSendGuard(func(ctx context.Context, fn func() error) error {
		c.retrySendMu.Lock()
		c.retrySending.Add(1)
		defer func() {
			c.retrySending.Add(-1)
			c.retrySendMu.Unlock()
		}()
		return fn()
	})
	c.retryCoord = rc
	return c
}

// StatusChan returns the read-only channel of emitted StatusEvents.
func (c *AutomationController) StatusChan() <-chan StatusEvent {
	if c == nil {
		return nil
	}
	return c.statusChan
}

// SetDiscoveredTokens updates the list of discovered extension tokens.
func (c *AutomationController) SetDiscoveredTokens(tokens []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.discoveredTokens = append([]string(nil), tokens...)
}

func (c *AutomationController) getDiscoveredTokens() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.discoveredTokens...)
}

func (c *AutomationController) resolveTimelineDir() string {
	c.mu.Lock()
	dir := strings.TrimSpace(c.timelineDir)
	c.mu.Unlock()
	if dir != "" {
		return dir
	}
	return "logs"
}

func (c *AutomationController) clearDiagnosticKey() {
	c.mu.Lock()
	c.lastDiagKey = ""
	c.mu.Unlock()
}

func (c *AutomationController) recordDiagnosticTimeline(key, eventType, message string, details map[string]any) {
	c.mu.Lock()
	if key != "" && c.lastDiagKey == key {
		c.mu.Unlock()
		return
	}
	c.lastDiagKey = key
	c.mu.Unlock()
	manager.LogSwitchEvent(c.resolveTimelineDir(), eventType, message, details)
}

// SetEnabled enables or disables automated switching and synchronizes background stream monitoring.
func (c *AutomationController) SetEnabled(enabled bool) {
	if c == nil {
		return
	}
	c.enabled.Store(enabled)
	c.syncMonitoring()
}

// IsEnabled reports whether automated switching is currently enabled.
func (c *AutomationController) IsEnabled() bool {
	if c == nil {
		return false
	}
	return c.enabled.Load()
}

// SetQuotaRefresh registers a callback to trigger an immediate telemetry refresh after switches.
func (c *AutomationController) SetQuotaRefresh(fn func()) {
	c.mu.Lock()
	c.refreshNow = fn
	c.mu.Unlock()
}

// SetTosStateChangedHandler registers a callback invoked when an account's TOS-blocked state changes.
func (c *AutomationController) SetTosStateChangedHandler(fn func(string, bool)) {
	c.mu.Lock()
	c.onTosStateChanged = fn
	c.mu.Unlock()
}

func (c *AutomationController) notifyTosStateChanged(email string, blocked bool) {
	c.mu.Lock()
	cb := c.onTosStateChanged
	c.mu.Unlock()
	if cb != nil {
		cb(email, blocked)
	}
}

func (c *AutomationController) resolveActiveEmailForTos() string {
	if c == nil || c.mgr == nil {
		return ""
	}
	ov, err := c.mgr.SyncAndGetAccountStates(c.monitorContext())
	if err != nil || ov == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(ov.ActiveEmail))
}

func (c *AutomationController) requestFreshQuota() {
	c.mu.Lock()
	fn := c.refreshNow
	c.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (c *AutomationController) monitorContext() context.Context {
	c.monitorMu.Lock()
	defer c.monitorMu.Unlock()
	if c.ctx != nil {
		return c.ctx
	}
	return context.Background()
}

func (c *AutomationController) syncMonitoring() {
	c.monitorMu.Lock()
	defer c.monitorMu.Unlock()
	if c.retryCoord == nil {
		return
	}
	if c.running.Load() && c.enabled.Load() {
		c.retryCoord.Start(c.ctx)
	} else {
		c.retryCoord.Stop()
	}
}

// BeginManualSwitch marks a manual user-initiated switch as in progress to suppress concurrent auto-switches.
func (c *AutomationController) BeginManualSwitch() {
	if c == nil {
		return
	}
	c.manualSwitch.Store(true)
}

// EndManualSwitch clears the manual switch flag and invalidates the retry coordinator session.
func (c *AutomationController) EndManualSwitch() {
	if c == nil {
		return
	}
	c.manualSwitch.Store(false)
	if c.retryCoord != nil {
		c.retryCoord.InvalidateSession()
	}
}

// IsBusy reports whether an auto-switch, manual switch, or retry send is currently active.
func (c *AutomationController) IsBusy() bool {
	if c == nil {
		return false
	}
	return c.isSwitching.Load() || c.manualSwitch.Load() || c.retrySending.Load() > 0
}

// EmitStatus sends a non-blocking StatusEvent to StatusChan.
func (c *AutomationController) EmitStatus(code StatusCode, message string, details any) {
	if c == nil || c.statusChan == nil {
		return
	}
	ev := StatusEvent{
		Code:      code,
		Message:   message,
		Timestamp: time.Now().UTC(),
		Details:   details,
	}
	select {
	case c.statusChan <- ev:
	default:
	}
}

// Start activates the AutomationController under parentCtx.
func (c *AutomationController) Start(parentCtx context.Context) {
	if c == nil {
		return
	}
	c.monitorMu.Lock()
	if c.running.Load() {
		c.monitorMu.Unlock()
		return
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	c.ctx, c.cancel = context.WithCancel(parentCtx)
	c.running.Store(true)
	c.monitorMu.Unlock()
	c.syncMonitoring()
}

// Stop halts the AutomationController and its RetryCoordinator.
func (c *AutomationController) Stop() {
	if c == nil {
		return
	}
	c.monitorMu.Lock()
	c.running.Store(false)
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.monitorMu.Unlock()
	if c.retryCoord != nil {
		c.retryCoord.Stop()
	}
}

func (c *AutomationController) defaultFindClient(ctx context.Context) (*connector.Client, error) {
	info, err := connector.DiscoverLanguageServerContext(ctx)
	if err != nil {
		return nil, err
	}
	return connector.NewClient(info), nil
}

func (c *AutomationController) findClient(ctx context.Context) (*connector.Client, error) {
	if c != nil && c.clientFinder != nil {
		return c.clientFinder(ctx)
	}
	return c.defaultFindClient(ctx)
}

func (c *AutomationController) accountOverview(ctx context.Context) (*manager.AccountOverview, error) {
	if c.overviewFn != nil {
		return c.overviewFn(ctx)
	}
	return c.mgr.SyncAndGetAccountStates(ctx)
}
func (c *AutomationController) switchAccount(ctx context.Context, email string, opts manager.SwitchOptions) (*manager.SwitchResult, error) {
	if c.switchFn != nil {
		return c.switchFn(ctx, email, opts)
	}
	return c.mgr.SwitchAccountWithOptions(ctx, email, opts)
}
