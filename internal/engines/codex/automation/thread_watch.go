package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
)

type ThreadWatcher struct {
	sqlitePath   string
	controller   *AutomationController
	mu           sync.Mutex
	turnStates   map[string]string
	watchCtx     context.Context
	cancel       context.CancelFunc
	brokerClient *broker.Client
	brokerCancel context.CancelFunc
}

func NewThreadWatcher(sqlitePath string, controller *AutomationController) *ThreadWatcher {
	return &ThreadWatcher{
		sqlitePath: strings.TrimSpace(sqlitePath),
		controller: controller,
		turnStates: make(map[string]string),
	}
}

func (w *ThreadWatcher) AttachBroker(client *broker.Client) {
	w.mu.Lock()
	if w.brokerCancel != nil {
		w.brokerCancel()
		w.brokerCancel = nil
	}
	w.brokerClient = client
	parent := w.watchCtx
	var bCtx context.Context
	if client != nil && parent != nil {
		bCtx, w.brokerCancel = context.WithCancel(parent)
	}
	w.mu.Unlock()

	if client != nil && bCtx != nil {
		go w.watchBrokerEvents(bCtx, client)
	}
}

func (w *ThreadWatcher) Start(ctx context.Context) {
	w.mu.Lock()
	if w.cancel != nil {
		w.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	w.watchCtx, w.cancel = context.WithCancel(ctx)
	watchCtx := w.watchCtx
	bc := w.brokerClient
	var bCtx context.Context
	if bc != nil {
		bCtx, w.brokerCancel = context.WithCancel(watchCtx)
	}
	w.mu.Unlock()

	go w.Watch(watchCtx)
	if bc != nil && bCtx != nil {
		go w.watchBrokerEvents(bCtx, bc)
	}
}

func (w *ThreadWatcher) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	bCancel := w.brokerCancel
	w.cancel = nil
	w.brokerCancel = nil
	w.watchCtx = nil
	w.mu.Unlock()

	if bCancel != nil {
		bCancel()
	}
	if cancel != nil {
		cancel()
	}
}

func (w *ThreadWatcher) CheckStartupBaseline(ctx context.Context) error {
	if w == nil || w.controller == nil || w.controller.IsBusy() {
		return nil
	}
	turns, err := ipc.ScanTelemetryBlockingTurns(ctx, w.sqlitePath)
	if err != nil {
		w.reportReadError(err)
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range turns {
		key := t.ThreadID + ":" + t.TurnID
		status := strings.ToLower(strings.TrimSpace(t.Status))
		if t.ErrorJSON != "" {
			var rawErr ipc.RawTurnError
			if json.Unmarshal([]byte(t.ErrorJSON), &rawErr) == nil && ipc.IsQuotaError(&rawErr) {
				status = "quota_error"
			}
		}
		w.turnStates[key] = status
	}
	return nil
}

func (w *ThreadWatcher) Watch(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.pollOnce(ctx)
		}
	}
}

func (w *ThreadWatcher) pollOnce(ctx context.Context) {
	if w == nil || w.controller == nil || !w.controller.IsEnabled() || w.controller.IsBusy() {
		return
	}
	turns, err := ipc.ScanTelemetryBlockingTurns(ctx, w.sqlitePath)
	if err != nil {
		w.reportReadError(err)
		return
	}

	var hints []model.SessionHint
	w.mu.Lock()
	for _, t := range turns {
		key := t.ThreadID + ":" + t.TurnID
		prev := w.turnStates[key]
		cur := strings.ToLower(strings.TrimSpace(t.Status))
		isQuota := false
		if t.ErrorJSON != "" {
			var rawErr ipc.RawTurnError
			if json.Unmarshal([]byte(t.ErrorJSON), &rawErr) == nil && ipc.IsQuotaError(&rawErr) {
				cur = "quota_error"
				isQuota = true
			}
		}
		w.turnStates[key] = cur
		if isQuota && prev != "quota_error" {
			hints = append(hints, model.SessionHint{
				ThreadID: t.ThreadID,
				TurnID:   t.TurnID,
			})
		}
	}
	w.mu.Unlock()

	if len(hints) > 0 {
		w.triggerSwitch("thread_watch_quota_error", hints)
	}
}

func (w *ThreadWatcher) watchBrokerEvents(ctx context.Context, client *broker.Client) {
	for {
		if ctx.Err() != nil {
			return
		}
		err := client.SubscribeEvents(ctx, func(ev broker.BrokerEvent) {
			w.handleBrokerEvent(ev)
		})
		if ctx.Err() != nil {
			return
		}
		_ = err
		t := time.NewTimer(2 * time.Second)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return
		}
	}
}

func (w *ThreadWatcher) handleBrokerEvent(ev broker.BrokerEvent) {
	if w == nil || w.controller == nil || !w.controller.IsEnabled() {
		return
	}
	if len(ev.Params) == 0 {
		return
	}
	var payload struct {
		ThreadID string          `json:"threadId"`
		TurnID   string          `json:"turnId"`
		Status   string          `json:"status"`
		Error    json.RawMessage `json:"error"`
		Turn     *struct {
			ID     string          `json:"id"`
			Status string          `json:"status"`
			Error  json.RawMessage `json:"error"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(ev.Params, &payload); err != nil {
		return
	}

	threadID := strings.TrimSpace(payload.ThreadID)
	turnID := strings.TrimSpace(payload.TurnID)
	status := strings.TrimSpace(payload.Status)
	errRaw := payload.Error
	if payload.Turn != nil {
		if turnID == "" {
			turnID = strings.TrimSpace(payload.Turn.ID)
		}
		if status == "" {
			status = strings.TrimSpace(payload.Turn.Status)
		}
		if len(errRaw) == 0 {
			errRaw = payload.Turn.Error
		}
	}

	if parsedErr := parsePolymorphicCodexError(errRaw); parsedErr != nil {
		if w.controller.nativeRetry != nil {
			w.controller.nativeRetry.HandleStreamStateChanged(threadID, turnID, status, parsedErr.Code(), parsedErr.Message, parsedErr.WillRetry)
		}
		if ipc.IsQuotaError(parsedErr) && !parsedErr.WillRetry {
			key := threadID + ":" + turnID
			w.mu.Lock()
			already := w.turnStates[key] == "quota_error"
			w.turnStates[key] = "quota_error"
			w.mu.Unlock()
			if !already && threadID != "" {
				w.triggerSwitch("broker_quota_error", []model.SessionHint{{ThreadID: threadID, TurnID: turnID}})
			}
		}
	}
}

func parsePolymorphicCodexError(raw json.RawMessage) *ipc.RawTurnError {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var direct ipc.RawTurnError
	if json.Unmarshal(trimmed, &direct) == nil && (direct.Code() != "" || strings.TrimSpace(direct.Message) != "") {
		return &direct
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil {
		out := &ipc.RawTurnError{}
		if v, ok := obj["code"].(string); ok {
			out.ErrorInfo = strings.TrimSpace(v)
		} else if v, ok := obj["type"].(string); ok {
			out.ErrorInfo = strings.TrimSpace(v)
		}
		if v, ok := obj["message"].(string); ok {
			out.Message = strings.TrimSpace(v)
		}
		if v, ok := obj["willRetry"].(bool); ok {
			out.WillRetry = v
		}
		if out.ErrorInfo != "" || out.Message != "" {
			return out
		}
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil && strings.TrimSpace(s) != "" {
		return &ipc.RawTurnError{Message: strings.TrimSpace(s)}
	}
	return nil
}

func (w *ThreadWatcher) reportReadError(err error) {
	if w == nil || w.controller == nil || err == nil {
		return
	}
	w.controller.emitStatus(StatusWarning, fmt.Sprintf("thread watch read error: %v", err), nil)
}

func (w *ThreadWatcher) triggerSwitch(reason string, hints []model.SessionHint) {
	if w == nil || w.controller == nil {
		return
	}
	if err := w.controller.TriggerSwitchWithChats(reason, hints); err != nil {
		var se *model.SwitchError
		if !errors.As(err, &se) || se.Code != "busy" {
			w.controller.reportReactiveSwitchError(reason, hints, err)
		}
	}
}
