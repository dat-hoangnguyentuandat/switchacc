package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"switchacc/internal/core/preferences"
	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/telemetry"
)

type StatusCode string

const (
	StatusIdle        StatusCode = "IDLE"
	StatusEvaluating  StatusCode = "EVALUATING"
	StatusRetrying    StatusCode = "RETRYING"
	StatusSwitching   StatusCode = "SWITCHING"
	StatusSwitched    StatusCode = "SWITCHED"
	StatusNoCandidate StatusCode = "NO_CANDIDATE"
	StatusWarning     StatusCode = "WARNING"
	StatusError       StatusCode = "ERROR"
)

type CycleStatus string
type EntitlementStatus string
type QuotaCategory string

type StatusEvent struct {
	Code      StatusCode `json:"code"`
	Message   string     `json:"message"`
	Timestamp time.Time  `json:"timestamp"`
	Details   any        `json:"details,omitempty"`
}

type AccountStore interface {
	GetAccount(email string) (*model.CodexAccountEnvelope, error)
	ListAccounts() ([]*model.CodexAccountEnvelope, error)
}

type SessionReloader interface {
	GetActiveSessionEmail() (string, error)
}

type QuotaFetcher func(ctx context.Context, email string) (*telemetry.CodexQuotaData, error)

type CircuitBreaker struct {
	mu          sync.Mutex
	maxSwitches int
	window      time.Duration
	history     map[string][]time.Time
}

func NewCircuitBreaker(maxSwitches int, window time.Duration) *CircuitBreaker {
	if maxSwitches <= 0 {
		maxSwitches = 3
	}
	if window <= 0 {
		window = 10 * time.Minute
	}
	return &CircuitBreaker{
		maxSwitches: maxSwitches,
		window:      window,
		history:     make(map[string][]time.Time),
	}
}

type NativeRetryCoordinator struct {
	mu                sync.Mutex
	retrying          atomic.Bool
	currentRetryCount int
	monitoredTurnID   string
	controller        *AutomationController
}

func (n *NativeRetryCoordinator) IsRetrying() bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.retrying.Load()
}

func (n *NativeRetryCoordinator) HandleStreamStateChanged(threadID, turnID, status, errCode, errMsg string, willRetry bool) {
	if n == nil {
		return
	}
	n.mu.Lock()
	if willRetry {
		n.retrying.Store(true)
		n.monitoredTurnID = turnID
		n.currentRetryCount++
		count := n.currentRetryCount
		n.mu.Unlock()
		if n.controller != nil {
			n.controller.emitStatus(StatusRetrying, fmt.Sprintf("Codex native retry #%d for turn %s", count, turnID), nil)
		}
		return
	}
	if n.monitoredTurnID == turnID || !willRetry {
		n.retrying.Store(false)
		n.currentRetryCount = 0
		n.monitoredTurnID = ""
	}
	n.mu.Unlock()

	if ipc.IsQuotaErrorCodeOrMessage(errCode, errMsg) && n.controller != nil {
		n.controller.lastQuotaFailure.Store(time.Now().UnixMilli())
		n.controller.emitStatus(StatusEvaluating, fmt.Sprintf("Quota error detected on thread %s", threadID), nil)
	}
}

type ControllerConfig struct {
	Store           AccountStore
	Reloader        SessionReloader
	Switcher        model.Switcher
	Gate            *SwitchGate
	Pool            *telemetry.TelemetryPool
	Cache           *telemetry.QuotaCache
	Fetcher         QuotaFetcher
	SafetyStop      *SafetyStopManager
	PreferencesPath string
	SqlitePath      string
	Broker          *broker.Client
	TimelineDir     string
	CircuitBreaker  *CircuitBreaker
	OnStatus        func(StatusEvent)
	OnSwitch        func(string)
}

type AutomationController struct {
	AccountPool      func() preferences.AccountPool
	enabled          atomic.Bool
	isSwitching      atomic.Bool
	evaluating       atomic.Bool
	lastQuotaFailure atomic.Int64
	running          atomic.Bool
	statusChan       chan StatusEvent
	store            AccountStore
	reloader         SessionReloader
	switcher         model.Switcher
	gate             *SwitchGate
	pool             *telemetry.TelemetryPool
	cache            *telemetry.QuotaCache
	fetcher          QuotaFetcher
	safetyStop       *SafetyStopManager
	nativeRetry      *NativeRetryCoordinator
	circuitBreaker   *CircuitBreaker
	watcher          *ThreadWatcher
	brokerClient     *broker.Client
	sqlitePath       string
	timelineDir      string
	onStatus         func(StatusEvent)
	onSwitch         func(string)
	mu               sync.Mutex
	ctx              context.Context
	cancel           context.CancelFunc
}

func NewAutomationController(cfg ControllerConfig) *AutomationController {
	c := &AutomationController{
		statusChan:     make(chan StatusEvent, 32),
		store:          cfg.Store,
		reloader:       cfg.Reloader,
		switcher:       cfg.Switcher,
		gate:           cfg.Gate,
		pool:           cfg.Pool,
		cache:          cfg.Cache,
		fetcher:        cfg.Fetcher,
		safetyStop:     cfg.SafetyStop,
		circuitBreaker: cfg.CircuitBreaker,
		brokerClient:   cfg.Broker,
		sqlitePath:     cfg.SqlitePath,
		timelineDir:    cfg.TimelineDir,
		onStatus:       cfg.OnStatus,
		onSwitch:       cfg.OnSwitch,
	}
	if c.fetcher == nil && c.pool != nil {
		c.fetcher = func(ctx context.Context, email string) (*telemetry.CodexQuotaData, error) {
			return c.pool.PollAccount(ctx, email)
		}
	}
	if c.safetyStop == nil && cfg.PreferencesPath != "" {
		c.safetyStop = NewSafetyStopManager(
			DefaultPreferencesPersister(cfg.PreferencesPath),
			func(ev StatusEvent) { c.emitStatus(ev.Code, ev.Message, ev.Details) },
			func() { c.SetEnabled(false) },
		)
	}
	if c.circuitBreaker == nil {
		c.circuitBreaker = NewCircuitBreaker(3, 10*time.Minute)
	}
	c.nativeRetry = &NativeRetryCoordinator{controller: c}
	c.watcher = NewThreadWatcher(c.sqlitePath, c)
	if c.brokerClient != nil {
		c.watcher.AttachBroker(c.brokerClient)
	}
	return c
}

func (c *AutomationController) Start(parent context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running.Load() {
		return nil
	}
	if parent == nil {
		parent = context.Background()
	}
	c.ctx, c.cancel = context.WithCancel(parent)
	c.running.Store(true)
	if c.watcher != nil {
		_ = c.watcher.CheckStartupBaseline(c.ctx)
		c.watcher.Start(c.ctx)
	}
	c.emitStatus(StatusIdle, "Automation Controller started", nil)
	return nil
}

func (c *AutomationController) Stop() {
	c.mu.Lock()
	if !c.running.Load() {
		c.mu.Unlock()
		return
	}
	c.running.Store(false)
	cancel := c.cancel
	c.cancel = nil
	watcher := c.watcher
	c.mu.Unlock()

	if watcher != nil {
		watcher.Stop()
	}
	if cancel != nil {
		cancel()
	}
	c.emitStatus(StatusIdle, "Automation Controller stopped", nil)
}

func (c *AutomationController) SetEnabled(enabled bool) {
	c.enabled.Store(enabled)
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	c.emitStatus(StatusIdle, fmt.Sprintf("Automation Controller %s", state), nil)
}

func (c *AutomationController) IsEnabled() bool {
	return c.enabled.Load()
}

func (c *AutomationController) IsBusy() bool {
	if c.isSwitching.Load() || c.evaluating.Load() {
		return true
	}
	if c.switcher != nil && c.switcher.IsBusy() {
		return true
	}
	if c.nativeRetry != nil && c.nativeRetry.IsRetrying() {
		return true
	}
	return false
}

func (c *AutomationController) OnTelemetryUpdate(email string, data *telemetry.CodexQuotaData) {
	if !c.enabled.Load() || c.IsBusy() {
		return
	}
	if c.reloader == nil {
		c.emitStatus(StatusWarning, "reloader is nil", nil)
		return
	}
	activeEmail, err := c.reloader.GetActiveSessionEmail()
	if err != nil {
		c.emitStatus(StatusWarning, fmt.Sprintf("active_read failed: %v", err), nil)
		return
	}
	normActive := strings.ToLower(strings.TrimSpace(activeEmail))
	normUpdated := strings.ToLower(strings.TrimSpace(email))
	if normActive == "" || (normUpdated != "" && normUpdated != normActive) {
		return
	}
	if data == nil && c.cache != nil {
		data, _ = c.cache.Get(normActive)
	}
	if data == nil {
		return
	}

	if !c.evaluating.CompareAndSwap(false, true) {
		return
	}
	defer c.evaluating.Store(false)

	c.emitStatus(StatusEvaluating, fmt.Sprintf("Evaluating quota for %s", normActive), nil)
	if isQuotaAuthError(data) {
		msg := strings.TrimSpace(data.ErrorMessage)
		if msg == "" {
			msg = data.ErrorCode
		}
		c.emitStatus(StatusWarning, fmt.Sprintf("auth_error for %s: %s", normActive, msg), map[string]any{
			"email":      normActive,
			"error_code": data.ErrorCode,
			"auth_error": true,
		})
		return
	}
	state := EvaluateActiveQuota(data)
	if state == QuotaUncertain {
		c.emitStatus(StatusIdle, fmt.Sprintf("quota uncertain for %s", normActive), nil)
		return
	}
	if state != QuotaDepleted {
		c.emitStatus(StatusIdle, fmt.Sprintf("quota healthy (5h: %.1f%%, weekly: %.1f%%)", data.Fraction5h*100, data.FractionWeek*100), nil)
		return
	}
	if !c.telemetryMaySwitch(c.ctx) {
		return
	}
	_ = c.TriggerSwitchWithChats("quota_depleted", nil)
}

func (c *AutomationController) TriggerSwitchWithChats(reason string, hints []model.SessionHint) error {
	if !c.enabled.Load() {
		return errors.New("automation is disabled")
	}
	if c.switcher == nil {
		return errors.New("missing Codex switch service")
	}
	if !c.isSwitching.CompareAndSwap(false, true) {
		return &model.SwitchError{Scope: "admission", Code: "busy", Stage: "switching"}
	}
	defer c.isSwitching.Store(false)

	c.emitStatus(StatusSwitching, fmt.Sprintf("Switching Codex account (reason: %s)", reason), nil)
	return c.executeSwitchLocked(reason, hints)
}

func (c *AutomationController) executeSwitchLocked(reason string, hints []model.SessionHint) error {
	if c.reloader == nil {
		c.emitStatus(StatusError, "Reloader is nil", nil)
		return errors.New("reloader is nil")
	}
	if c.store == nil {
		c.emitStatus(StatusError, "Account store is nil", nil)
		return errors.New("account store is nil")
	}
	if isTelemetryTriggerReason(reason) && !c.telemetryMaySwitch(c.ctx) {
		c.emitStatus(StatusIdle, fmt.Sprintf("Auto-switch deferred: blocking turn active (reason: %s)", reason), nil)
		return nil
	}

	candidates, err := c.buildCandidateEmails()
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		c.emitStatus(StatusNoCandidate, "No eligible Codex account", nil)
		if c.safetyStop != nil {
			_ = c.safetyStop.ExecuteSafetyStop("No eligible Codex account")
		}
		return &model.SwitchError{Scope: "target", Code: "no_candidates", Stage: "selecting"}
	}

	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	res, err := c.switcher.Run(ctx, model.SwitchRequest{
		Source:          model.SwitchSourceAuto,
		CandidateEmails: candidates,
		QuotaHints:      hints,
	})
	if err != nil {
		var se *model.SwitchError
		if errors.As(err, &se) && se.Code == "no_candidates" {
			c.emitStatus(StatusNoCandidate, "No eligible Codex account", nil)
			if c.safetyStop != nil {
				_ = c.safetyStop.ExecuteSafetyStop("No eligible Codex account")
			}
		} else {
			c.emitStatus(StatusError, fmt.Sprintf("Auto-switch failed: %v", err), nil)
		}
		return err
	}

	c.emitStatus(StatusSwitched, fmt.Sprintf("Switched to %s", res.TargetEmail), map[string]any{
		"target": res.TargetEmail,
		"reason": reason,
		"chats":  hints,
	})
	if c.onSwitch != nil && res.TargetEmail != "" {
		c.onSwitch(res.TargetEmail)
	}
	return nil
}

func (c *AutomationController) buildCandidateEmails() ([]string, error) {
	activeEmail, err := c.reloader.GetActiveSessionEmail()
	if err != nil {
		return nil, err
	}
	accounts, err := c.store.ListAccounts()
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}

	cands := make([]CandidateAccount, 0, len(accounts))
	for i, acc := range accounts {
		if acc == nil {
			continue
		}
		email := strings.ToLower(strings.TrimSpace(acc.Email))
		toks, tErr := acc.GetTokens()
		ca := CandidateAccount{
			Email:         email,
			OriginalIndex: i,
			Status:        acc.Status,
			TokenValid:    tErr == nil && toks.IsValid(),
			PlanType:      acc.PlanType,
		}
		if c.cache != nil {
			if q, ok := c.cache.Get(email); ok && q != nil {
				ca.Fraction5h = q.Fraction5h
				ca.FractionWeek = q.FractionWeek
				ca.IsWeeklyOnly = q.IsWeeklyOnly
				ca.IsError = q.IsError || !q.HasData
			} else {
				ca.IsError = true
			}
		}
		cands = append(cands, ca)
	}

	eligible, _ := FilterEligibleCandidates(cands, activeEmail)
	sorted := SortCandidates(eligible)
	if c.AccountPool != nil {
		sorted = preferences.SelectPool(c.AccountPool(), sorted, func(a CandidateAccount) string { return a.Email })
	}
	out := make([]string, 0, len(sorted))
	for _, s := range sorted {
		out = append(out, s.Email)
	}
	return out, nil
}

func isQuotaAuthError(data *telemetry.CodexQuotaData) bool {
	if data == nil {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(data.ErrorCode))
	switch code {
	case "auth_error", "auth_required", "access_denied":
		return true
	}
	if data.IsError {
		msg := strings.ToLower(strings.TrimSpace(data.ErrorMessage))
		if strings.Contains(msg, "auth_error") || strings.Contains(msg, "auth_required") ||
			strings.Contains(msg, "http 401") || strings.Contains(msg, "http 403") {
			return true
		}
	}
	return false
}

func isTelemetryTriggerReason(reason string) bool {
	r := strings.ToLower(strings.TrimSpace(reason))
	return r == "telem" || r == "quota" || r == "quota_depleted" || r == "telemetry"
}

func isTurnStartedStale(startedAtMS int64, now time.Time) bool {
	if startedAtMS <= 0 {
		return true
	}
	t := time.UnixMilli(startedAtMS)
	return now.Sub(t) > 15*time.Minute
}

func (c *AutomationController) telemetryMaySwitch(ctx context.Context) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	sCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	turns, err := ipc.ScanTelemetryBlockingTurns(sCtx, c.sqlitePath)
	if err != nil {
		return true
	}
	now := time.Now()
	for _, t := range turns {
		status := strings.ToLower(strings.TrimSpace(t.Status))
		if status == "inprogress" || status == "running" {
			if !isTurnStartedStale(t.StartedAt, now) {
				if t.ErrorJSON != "" {
					var rawErr ipc.RawTurnError
					if json.Unmarshal([]byte(t.ErrorJSON), &rawErr) == nil && ipc.IsQuotaError(&rawErr) {
						continue
					}
				}
				return false
			}
		}
	}
	return true
}

func (c *AutomationController) emitStatus(code StatusCode, message string, details any) {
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
	if c.onStatus != nil {
		c.onStatus(ev)
	}
}
