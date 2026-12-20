package broker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	maxJSONLFrameBytes  = 32 << 20 // 32 MiB
	brokerRPCIDPrefix   = "tcs-broker-"
	defaultResumePrompt = "Continue from where you left off"
)

type MultiplexerConfig struct {
	CodexHome string
	BrokerPID int
	CodexPID  int
	Token     string
}

type pendingServerReq struct {
	ThreadID string
	Method   string
}

type rawJSONRPCEnvelope struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type jsonRPCErrorObj struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type Multiplexer struct {
	cfg             MultiplexerConfig
	desktopIn       io.Reader
	desktopOut      io.Writer
	codexIn         io.Writer
	codexOut        io.Reader
	codexStdinMu    sync.Mutex
	desktopStdoutMu sync.Mutex
	seq             atomic.Uint64

	mu                   sync.Mutex
	initialized          bool
	closed               bool
	closedCh             chan struct{}
	brokerPending        map[string]chan []byte
	desktopPendingResume map[string]string
	pendingServerReqs    map[string]pendingServerReq
	desktopLoadedThreads map[string]bool
	threadLoadWaiters    map[string][]chan LiveThreadState
	threads              map[string]*LiveThreadState
	nextSubID            uint64
	subscribers          map[uint64]chan BrokerEvent
}

// NewMultiplexer constructs a Multiplexer bridging Codex Desktop stdio and codex app-server stdio.
func NewMultiplexer(cfg MultiplexerConfig, desktopIn io.Reader, desktopOut io.Writer, codexIn io.Writer, codexOut io.Reader) *Multiplexer {
	return &Multiplexer{
		cfg:                  cfg,
		desktopIn:            desktopIn,
		desktopOut:           desktopOut,
		codexIn:              codexIn,
		codexOut:             codexOut,
		closedCh:             make(chan struct{}),
		brokerPending:        make(map[string]chan []byte),
		desktopPendingResume: make(map[string]string),
		pendingServerReqs:    make(map[string]pendingServerReq),
		desktopLoadedThreads: make(map[string]bool),
		threadLoadWaiters:    make(map[string][]chan LiveThreadState),
		threads:              make(map[string]*LiveThreadState),
		subscribers:          make(map[uint64]chan BrokerEvent),
	}
}

func (m *Multiplexer) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.closedCh)
	for id, ch := range m.brokerPending {
		close(ch)
		delete(m.brokerPending, id)
	}
	for tid, waiters := range m.threadLoadWaiters {
		for _, ch := range waiters {
			close(ch)
		}
		delete(m.threadLoadWaiters, tid)
	}
	m.mu.Unlock()
}

func (m *Multiplexer) IsInitialized() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.initialized
}

func (m *Multiplexer) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	defer m.Close()

	desktopDone := make(chan error, 1)
	codexDone := make(chan error, 1)

	go func() {
		err := m.pumpDesktopToCodex()
		if closer, ok := m.codexIn.(io.Closer); ok {
			_ = closer.Close()
		}
		desktopDone <- err
	}()

	go func() {
		codexDone <- m.pumpCodexToDesktop()
	}()

	select {
	case err := <-codexDone:
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	case err := <-desktopDone:
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case cerr := <-codexDone:
			if cerr != nil && !errors.Is(cerr, io.EOF) {
				return cerr
			}
		case <-timer.C:
		case <-ctx.Done():
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func readJSONLLine(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > maxJSONLFrameBytes {
			return nil, ErrFrameTooLarge
		}
		if len(buf) == 0 && err == nil {
			out := make([]byte, len(chunk))
			copy(out, chunk)
			return out, nil
		}
		buf = append(buf, chunk...)
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(buf) > 0 {
			return buf, nil
		}
		return nil, err
	}
}

func writeJSONLLine(mu *sync.Mutex, w io.Writer, line []byte) error {
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	trimmed := bytes.TrimRight(line, "\r\n")
	if _, err := w.Write(trimmed); err != nil {
		return err
	}
	_, err := w.Write([]byte{'\n'})
	return err
}

func canonicalIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	return string(trimmed)
}

func decodeStringID(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 || trimmed[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", false
	}
	return s, true
}

func isNullOrEmptyRaw(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func (m *Multiplexer) pumpDesktopToCodex() error {
	reader := bufio.NewReaderSize(m.desktopIn, 64*1024)
	for {
		line, err := readJSONLLine(reader)
		if err != nil {
			return err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var env rawJSONRPCEnvelope
		if json.Unmarshal(trimmed, &env) == nil {
			m.observeDesktopFrame(env)
		}
		if err := writeJSONLLine(&m.codexStdinMu, m.codexIn, trimmed); err != nil {
			return err
		}
	}
}

func (m *Multiplexer) pumpCodexToDesktop() error {
	reader := bufio.NewReaderSize(m.codexOut, 64*1024)
	for {
		line, err := readJSONLLine(reader)
		if err != nil {
			return err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var env rawJSONRPCEnvelope
		if json.Unmarshal(trimmed, &env) == nil {
			if env.Method == "" && !isNullOrEmptyRaw(env.ID) {
				if idStr, ok := decodeStringID(env.ID); ok && strings.HasPrefix(idStr, brokerRPCIDPrefix) {
					cp := make([]byte, len(trimmed))
					copy(cp, trimmed)
					if m.deliverBrokerResponse(idStr, cp) {
						continue
					}
				}
			}
			m.observeCodexFrame(env)
		}
		if err := writeJSONLLine(&m.desktopStdoutMu, m.desktopOut, trimmed); err != nil {
			return err
		}
	}
}

func (m *Multiplexer) deliverBrokerResponse(id string, raw []byte) bool {
	m.mu.Lock()
	ch, ok := m.brokerPending[id]
	if ok {
		delete(m.brokerPending, id)
	}
	m.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- raw:
	default:
	}
	return true
}

func (m *Multiplexer) observeDesktopFrame(env rawJSONRPCEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch env.Method {
	case "initialized":
		m.initialized = true
		return
	case "thread/resume":
		idKey := canonicalIDKey(env.ID)
		tid := extractThreadIDFromParams(env.Params)
		if idKey != "" && tid != "" {
			m.desktopPendingResume[idKey] = tid
		}
		return
	}

	if env.Method == "" && !isNullOrEmptyRaw(env.ID) {
		idKey := canonicalIDKey(env.ID)
		if req, ok := m.pendingServerReqs[idKey]; ok {
			delete(m.pendingServerReqs, idKey)
			if st, exists := m.threads[req.ThreadID]; exists {
				var remaining []string
				for _, r := range m.pendingServerReqs {
					if r.ThreadID == req.ThreadID {
						remaining = append(remaining, r.Method)
					}
				}
				st.PendingServerRequests = remaining
			}
		}
	}
}

func (m *Multiplexer) observeCodexFrame(env rawJSONRPCEnvelope) {
	nowMS := time.Now().UnixMilli()
	idKey := canonicalIDKey(env.ID)

	m.mu.Lock()
	defer m.mu.Unlock()

	getOrCreateThread := func(tid string) *LiveThreadState {
		st, ok := m.threads[tid]
		if !ok {
			st = &LiveThreadState{
				ThreadID:      tid,
				DesktopLoaded: m.desktopLoadedThreads[tid],
			}
			m.threads[tid] = st
		}
		return st
	}

	broadcast := func(ev BrokerEvent) {
		for _, ch := range m.subscribers {
			select {
			case ch <- ev:
			default:
			}
		}
	}

	// Response to desktop's thread/resume request
	if env.Method == "" && idKey != "" {
		if tid, ok := m.desktopPendingResume[idKey]; ok {
			delete(m.desktopPendingResume, idKey)
			if isNullOrEmptyRaw(env.Error) {
				m.desktopLoadedThreads[tid] = true
				st := getOrCreateThread(tid)
				st.DesktopLoaded = true
				st.LastEventAtMS = nowMS
				hydrateStateFromThreadResumeResult(st, env.Result)
				cloned := st.Clone()
				if waiters := m.threadLoadWaiters[tid]; len(waiters) > 0 {
					for _, wch := range waiters {
						select {
						case wch <- cloned:
						default:
						}
					}
					delete(m.threadLoadWaiters, tid)
				}
				broadcast(BrokerEvent{
					Method:      "thread/resume",
					ThreadID:    tid,
					TimestampMS: nowMS,
					State:       &cloned,
				})
			}
		}
		return
	}

	// Server-to-client request requiring user attention
	if idKey != "" && env.Method != "" && isUserAttentionServerRequest(env.Method) {
		tid := extractThreadIDFromParams(env.Params)
		if tid != "" {
			m.pendingServerReqs[idKey] = pendingServerReq{
				ThreadID: tid,
				Method:   env.Method,
			}
			st := getOrCreateThread(tid)
			var pending []string
			for _, r := range m.pendingServerReqs {
				if r.ThreadID == tid {
					pending = append(pending, r.Method)
				}
			}
			st.PendingServerRequests = pending
			st.LastEventAtMS = nowMS
			cloned := st.Clone()
			broadcast(BrokerEvent{
				Method:      env.Method,
				ThreadID:    tid,
				Params:      env.Params,
				TimestampMS: nowMS,
				State:       &cloned,
			})
		}
		return
	}

	switch env.Method {
	case "thread/status/changed":
		var p struct {
			ThreadID string          `json:"threadId"`
			Status   json.RawMessage `json:"status"`
		}
		if json.Unmarshal(env.Params, &p) == nil {
			tid := strings.TrimSpace(p.ThreadID)
			if tid != "" {
				st := getOrCreateThread(tid)
				applyRuntimeStatus(st, p.Status)
				st.LastEventAtMS = nowMS
				cloned := st.Clone()
				broadcast(BrokerEvent{
					Method:      env.Method,
					ThreadID:    tid,
					Params:      env.Params,
					TimestampMS: nowMS,
					State:       &cloned,
				})
			}
		}

	case "thread/closed":
		tid := extractThreadIDFromParams(env.Params)
		if tid != "" {
			delete(m.desktopLoadedThreads, tid)
			if st, ok := m.threads[tid]; ok {
				st.DesktopLoaded = false
				st.RuntimeStatus = "notLoaded"
				st.LastEventAtMS = nowMS
			}
		}

	case "turn/started":
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"turn"`
		}
		if json.Unmarshal(env.Params, &p) == nil {
			tid := strings.TrimSpace(p.ThreadID)
			if tid != "" {
				st := getOrCreateThread(tid)
				if turnID := strings.TrimSpace(p.Turn.ID); turnID != "" {
					st.LatestTurnID = turnID
				}
				status := strings.TrimSpace(p.Turn.Status)
				if status == "" {
					status = "inProgress"
				}
				st.LatestTurnStatus = status
				st.RuntimeStatus = "active"
				st.LatestError = nil
				st.WillRetry = false
				st.LastEventAtMS = nowMS
				cloned := st.Clone()
				broadcast(BrokerEvent{
					Method:      env.Method,
					ThreadID:    tid,
					TurnID:      st.LatestTurnID,
					Params:      env.Params,
					TimestampMS: nowMS,
					State:       &cloned,
				})
			}
		}

	case "turn/completed":
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID     string          `json:"id"`
				Status string          `json:"status"`
				Error  json.RawMessage `json:"error"`
			} `json:"turn"`
		}
		if json.Unmarshal(env.Params, &p) == nil {
			tid := strings.TrimSpace(p.ThreadID)
			if tid != "" {
				st := getOrCreateThread(tid)
				if turnID := strings.TrimSpace(p.Turn.ID); turnID != "" {
					st.LatestTurnID = turnID
				}
				if status := strings.TrimSpace(p.Turn.Status); status != "" {
					st.LatestTurnStatus = status
				}
				if !isNullOrEmptyRaw(p.Turn.Error) {
					trimmedErr := bytes.TrimSpace(p.Turn.Error)
					cp := make(json.RawMessage, len(trimmedErr))
					copy(cp, trimmedErr)
					st.LatestError = cp
				} else if strings.EqualFold(st.LatestTurnStatus, "completed") {
					st.LatestError = nil
				}
				st.WillRetry = false
				st.LastEventAtMS = nowMS
				cloned := st.Clone()
				broadcast(BrokerEvent{
					Method:      env.Method,
					ThreadID:    tid,
					TurnID:      st.LatestTurnID,
					Params:      env.Params,
					TimestampMS: nowMS,
					State:       &cloned,
				})
			}
		}

	case "error":
		var p struct {
			ThreadID  string          `json:"threadId"`
			TurnID    string          `json:"turnId"`
			Error     json.RawMessage `json:"error"`
			WillRetry bool            `json:"willRetry"`
		}
		if json.Unmarshal(env.Params, &p) == nil {
			tid := strings.TrimSpace(p.ThreadID)
			if tid != "" {
				st := getOrCreateThread(tid)
				if turnID := strings.TrimSpace(p.TurnID); turnID != "" {
					st.LatestTurnID = turnID
				}
				if !isNullOrEmptyRaw(p.Error) {
					trimmedErr := bytes.TrimSpace(p.Error)
					cp := make(json.RawMessage, len(trimmedErr))
					copy(cp, trimmedErr)
					st.LatestError = cp
				}
				st.WillRetry = p.WillRetry
				if !p.WillRetry && strings.EqualFold(st.LatestTurnStatus, "inProgress") {
					st.LatestTurnStatus = "failed"
				}
				st.LastEventAtMS = nowMS
				cloned := st.Clone()
				broadcast(BrokerEvent{
					Method:      env.Method,
					ThreadID:    tid,
					TurnID:      st.LatestTurnID,
					Params:      env.Params,
					TimestampMS: nowMS,
					State:       &cloned,
				})
			}
		}
	}
}

func (m *Multiplexer) subscribe() (uint64, chan BrokerEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextSubID++
	id := m.nextSubID
	ch := make(chan BrokerEvent, 128)
	m.subscribers[id] = ch
	return id, ch
}

func (m *Multiplexer) unsubscribe(id uint64) {
	m.mu.Lock()
	delete(m.subscribers, id)
	m.mu.Unlock()
}

func (m *Multiplexer) SendCodexRequest(ctx context.Context, method string, params any) (json.RawMessage, *jsonRPCErrorObj, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	seq := m.seq.Add(1)
	id := fmt.Sprintf("%s%d-%s", brokerRPCIDPrefix, seq, uuid.NewString())

	reqPayload := struct {
		JSONRPC string `json:"jsonrpc"`
		ID      string `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}
	rawReq, err := json.Marshal(reqPayload)
	if err != nil {
		return nil, nil, err
	}

	respCh := make(chan []byte, 1)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, nil, ErrBrokerUnavailable
	}
	m.brokerPending[id] = respCh
	m.mu.Unlock()

	if err := writeJSONLLine(&m.codexStdinMu, m.codexIn, rawReq); err != nil {
		m.mu.Lock()
		delete(m.brokerPending, id)
		m.mu.Unlock()
		return nil, nil, err
	}

	select {
	case rawResp, ok := <-respCh:
		if !ok {
			return nil, nil, ErrBrokerUnavailable
		}
		var env rawJSONRPCEnvelope
		if err := json.Unmarshal(rawResp, &env); err != nil {
			return nil, nil, fmt.Errorf("decode codex rpc response: %w", err)
		}
		if !isNullOrEmptyRaw(env.Error) {
			var rpcErr jsonRPCErrorObj
			if err := json.Unmarshal(env.Error, &rpcErr); err != nil {
				return nil, &jsonRPCErrorObj{Message: string(env.Error)}, nil
			}
			return nil, &rpcErr, nil
		}
		return env.Result, nil, nil
	case <-ctx.Done():
		m.mu.Lock()
		delete(m.brokerPending, id)
		m.mu.Unlock()
		return nil, nil, ctx.Err()
	case <-m.closedCh:
		m.mu.Lock()
		delete(m.brokerPending, id)
		m.mu.Unlock()
		return nil, nil, ErrBrokerUnavailable
	}
}

func (m *Multiplexer) HandleAccountRead(ctx context.Context) (AccountReadResult, error) {
	if !m.IsInitialized() {
		return AccountReadResult{}, ErrNotInitialized
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	raw, rpcErr, err := m.SendCodexRequest(callCtx, "account/read", map[string]any{})
	if err != nil {
		return AccountReadResult{}, err
	}
	if rpcErr != nil {
		return AccountReadResult{}, fmt.Errorf("codex account/read error (%d): %s", rpcErr.Code, rpcErr.Message)
	}

	var parsed struct {
		Account *struct {
			Type     string `json:"type"`
			Email    string `json:"email"`
			PlanType string `json:"planType"`
			UserID   string `json:"userId"`
		} `json:"account"`
		RequiresOpenAIAuth bool `json:"requiresOpenaiAuth"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return AccountReadResult{}, fmt.Errorf("decode account/read response: %w", err)
	}

	res := AccountReadResult{
		RequiresOpenAIAuth: parsed.RequiresOpenAIAuth,
	}
	if len(raw) > 0 {
		res.Raw = make(json.RawMessage, len(raw))
		copy(res.Raw, raw)
	}
	if parsed.Account != nil {
		res.AccountType = strings.TrimSpace(parsed.Account.Type)
		res.Email = strings.TrimSpace(parsed.Account.Email)
		res.PlanType = strings.TrimSpace(parsed.Account.PlanType)
		res.UserID = strings.TrimSpace(parsed.Account.UserID)
	}
	return res, nil
}

func (m *Multiplexer) Snapshot(threadIDs []string) SnapshotResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	loaded := make([]string, 0, len(m.desktopLoadedThreads))
	for tid, ok := range m.desktopLoadedThreads {
		if ok {
			loaded = append(loaded, tid)
		}
	}

	threads := make(map[string]LiveThreadState)
	if len(threadIDs) == 0 {
		for tid, st := range m.threads {
			threads[tid] = st.Clone()
		}
	} else {
		for _, rawTID := range threadIDs {
			tid := strings.TrimSpace(rawTID)
			if tid == "" {
				continue
			}
			if st, ok := m.threads[tid]; ok {
				threads[tid] = st.Clone()
			}
		}
	}

	return SnapshotResult{
		Threads:       threads,
		LoadedThreads: loaded,
	}
}

func (m *Multiplexer) WaitThreadLoaded(ctx context.Context, threadID string, timeout time.Duration) (WaitThreadLoadedResult, error) {
	tid := strings.TrimSpace(threadID)
	if tid == "" {
		return WaitThreadLoadedResult{}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	m.mu.Lock()
	if m.desktopLoadedThreads[tid] {
		var st LiveThreadState
		if existing, ok := m.threads[tid]; ok {
			st = existing.Clone()
		} else {
			st = LiveThreadState{ThreadID: tid, DesktopLoaded: true}
		}
		m.mu.Unlock()
		return WaitThreadLoadedResult{Loaded: true, State: st}, nil
	}
	ch := make(chan LiveThreadState, 1)
	m.threadLoadWaiters[tid] = append(m.threadLoadWaiters[tid], ch)
	m.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case st, ok := <-ch:
		if !ok {
			return WaitThreadLoadedResult{}, ErrBrokerUnavailable
		}
		return WaitThreadLoadedResult{Loaded: true, State: st}, nil
	case <-timer.C:
		m.removeThreadLoadWaiter(tid, ch)
		m.mu.Lock()
		var st LiveThreadState
		if existing, ok := m.threads[tid]; ok {
			st = existing.Clone()
		} else {
			st = LiveThreadState{ThreadID: tid, DesktopLoaded: m.desktopLoadedThreads[tid]}
		}
		loaded := m.desktopLoadedThreads[tid]
		m.mu.Unlock()
		return WaitThreadLoadedResult{Loaded: loaded, State: st}, nil
	case <-ctx.Done():
		m.removeThreadLoadWaiter(tid, ch)
		return WaitThreadLoadedResult{}, ctx.Err()
	case <-m.closedCh:
		m.removeThreadLoadWaiter(tid, ch)
		return WaitThreadLoadedResult{}, ErrBrokerUnavailable
	}
}

func (m *Multiplexer) removeThreadLoadWaiter(threadID string, target chan LiveThreadState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	waiters := m.threadLoadWaiters[threadID]
	for i, ch := range waiters {
		if ch == target {
			waiters = append(waiters[:i], waiters[i+1:]...)
			break
		}
	}
	if len(waiters) == 0 {
		delete(m.threadLoadWaiters, threadID)
	} else {
		m.threadLoadWaiters[threadID] = waiters
	}
}

func (m *Multiplexer) HandleStartTurn(ctx context.Context, params StartTurnParams) StartTurnResult {
	tid := strings.TrimSpace(params.ThreadID)
	if tid == "" {
		return StartTurnResult{Outcome: "failed", Error: "missing thread_id"}
	}
	prompt := strings.TrimSpace(params.Prompt)
	if prompt == "" {
		prompt = defaultResumePrompt
	}

	m.mu.Lock()
	if st, ok := m.threads[tid]; ok {
		if st.IsWaitingForUser() {
			m.mu.Unlock()
			return StartTurnResult{Outcome: "skipped", Reason: "waiting_for_user"}
		}
		if strings.EqualFold(st.LatestTurnStatus, "completed") {
			m.mu.Unlock()
			return StartTurnResult{Outcome: "skipped", Reason: "completed"}
		}
		if strings.EqualFold(st.RuntimeStatus, "active") || strings.EqualFold(st.LatestTurnStatus, "inProgress") {
			m.mu.Unlock()
			return StartTurnResult{Outcome: "skipped", Reason: "already_running"}
		}
		expected := strings.TrimSpace(params.ExpectedTurnID)
		if expected != "" && st.LatestTurnID != "" && st.LatestTurnID != expected {
			m.mu.Unlock()
			return StartTurnResult{Outcome: "skipped", Reason: "newer_turn"}
		}
	}
	m.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rpcParams := map[string]any{
		"threadId": tid,
		"input": []map[string]any{
			{
				"type":          "text",
				"text":          prompt,
				"text_elements": []any{},
			},
		},
	}

	raw, rpcErr, err := m.SendCodexRequest(callCtx, "turn/start", rpcParams)
	if err != nil {
		return StartTurnResult{Outcome: "failed", Error: err.Error()}
	}
	if rpcErr != nil {
		return StartTurnResult{
			Outcome: "failed",
			Error:   fmt.Sprintf("codex turn/start error (%d): %s", rpcErr.Code, rpcErr.Message),
		}
	}

	var resp struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	_ = json.Unmarshal(raw, &resp)
	return StartTurnResult{
		Outcome: "accepted",
		TurnID:  strings.TrimSpace(resp.Turn.ID),
	}
}

func (m *Multiplexer) ServeControlConn(ctx context.Context, conn net.Conn) {
	if ctx == nil {
		ctx = context.Background()
	}
	var closeOnce sync.Once
	closeConn := func() {
		closeOnce.Do(func() {
			_ = conn.Close()
		})
	}
	defer closeConn()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			closeConn()
		case <-m.closedCh:
			closeConn()
		case <-done:
		}
	}()

	reader := bufio.NewReaderSize(conn, 64*1024)
	var writeMu sync.Mutex

	sendResp := func(resp ControlResponse) error {
		raw, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		return writeJSONLLine(&writeMu, conn, raw)
	}

	for {
		line, err := readJSONLLine(reader)
		if err != nil {
			return
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}

		var req ControlRequest
		if err := json.Unmarshal(trimmed, &req); err != nil {
			_ = sendResp(ControlResponse{
				Error: &ControlError{
					Code:    "invalid_request",
					Message: "malformed control json",
				},
			})
			continue
		}

		if m.cfg.Token != "" && req.Token != m.cfg.Token {
			_ = sendResp(ControlResponse{
				ID: req.ID,
				Error: &ControlError{
					Code:    "unauthorized",
					Message: "invalid session token",
				},
			})
			return
		}

		switch req.Method {
		case MethodPing:
			res, _ := json.Marshal(PingResult{
				OK:          true,
				BrokerPID:   m.cfg.BrokerPID,
				CodexPID:    m.cfg.CodexPID,
				CodexHome:   m.cfg.CodexHome,
				Initialized: m.IsInitialized(),
			})
			if sendResp(ControlResponse{ID: req.ID, Result: res}) != nil {
				return
			}

		case MethodSnapshot:
			var p SnapshotParams
			if len(req.Params) > 0 {
				_ = json.Unmarshal(req.Params, &p)
			}
			res, _ := json.Marshal(m.Snapshot(p.ThreadIDs))
			if sendResp(ControlResponse{ID: req.ID, Result: res}) != nil {
				return
			}

		case MethodStartTurn:
			var p StartTurnParams
			if len(req.Params) > 0 {
				_ = json.Unmarshal(req.Params, &p)
			}
			res, _ := json.Marshal(m.HandleStartTurn(ctx, p))
			if sendResp(ControlResponse{ID: req.ID, Result: res}) != nil {
				return
			}

		case MethodWaitThreadLoaded:
			var p WaitThreadLoadedParams
			if len(req.Params) > 0 {
				_ = json.Unmarshal(req.Params, &p)
			}
			timeout := time.Duration(p.TimeoutMS) * time.Millisecond
			waitRes, err := m.WaitThreadLoaded(ctx, p.ThreadID, timeout)
			if err != nil {
				_ = sendResp(ControlResponse{
					ID:    req.ID,
					Error: &ControlError{Code: "wait_failed", Message: err.Error()},
				})
				return
			}
			res, _ := json.Marshal(waitRes)
			if sendResp(ControlResponse{ID: req.ID, Result: res}) != nil {
				return
			}

		case MethodAccountRead:
			accRes, err := m.HandleAccountRead(ctx)
			if err != nil {
				code := "account_read_failed"
				if errors.Is(err, ErrNotInitialized) {
					code = "not_initialized"
				}
				if sendResp(ControlResponse{
					ID:    req.ID,
					Error: &ControlError{Code: code, Message: err.Error()},
				}) != nil {
					return
				}
				continue
			}
			res, _ := json.Marshal(accRes)
			if sendResp(ControlResponse{ID: req.ID, Result: res}) != nil {
				return
			}

		case MethodSubscribeEvents:
			subID, ch := m.subscribe()
			defer m.unsubscribe(subID)

			ack, _ := json.Marshal(map[string]any{"subscribed": true})
			if sendResp(ControlResponse{ID: req.ID, Result: ack}) != nil {
				return
			}

			peerClosed := make(chan struct{})
			go func() {
				defer close(peerClosed)
				buf := make([]byte, 256)
				for {
					if _, err := reader.Read(buf); err != nil {
						return
					}
				}
			}()

			for {
				select {
				case ev := <-ch:
					rawEv, err := json.Marshal(controlEventEnvelope{Event: ev})
					if err != nil {
						continue
					}
					if writeJSONLLine(&writeMu, conn, rawEv) != nil {
						return
					}
				case <-peerClosed:
					return
				case <-ctx.Done():
					return
				case <-m.closedCh:
					return
				}
			}

		default:
			if sendResp(ControlResponse{
				ID: req.ID,
				Error: &ControlError{
					Code:    "unknown_method",
					Message: "unsupported broker method: " + req.Method,
				},
			}) != nil {
				return
			}
		}
	}
}

func isUserAttentionServerRequest(method string) bool {
	trimmed := strings.TrimSpace(method)
	switch trimmed {
	case "item/tool/requestOptionPicker",
		"mcpServer/elicitation/request",
		"item/tool/requestUserInput",
		"item/commandExecution/requestApproval",
		"item/permissions/requestApproval",
		"item/fileChange/requestApproval":
		return true
	}
	lower := strings.ToLower(trimmed)
	return strings.HasSuffix(lower, "requestapproval") ||
		strings.HasSuffix(lower, "requestuserinput") ||
		strings.HasSuffix(lower, "requestoptionpicker") ||
		strings.Contains(lower, "elicitation/request")
}

func extractThreadIDFromParams(raw json.RawMessage) string {
	var p struct {
		ThreadID string `json:"threadId"`
		Thread   *struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return ""
	}
	if tid := strings.TrimSpace(p.ThreadID); tid != "" {
		return tid
	}
	if p.Thread != nil {
		return strings.TrimSpace(p.Thread.ID)
	}
	return ""
}

func hydrateStateFromThreadResumeResult(st *LiveThreadState, raw json.RawMessage) {
	if st == nil || isNullOrEmptyRaw(raw) {
		return
	}
	var res struct {
		Thread *struct {
			Status json.RawMessage `json:"status"`
			Turns  []struct {
				ID     string          `json:"id"`
				Status string          `json:"status"`
				Error  json.RawMessage `json:"error"`
			} `json:"turns"`
		} `json:"thread"`
	}
	if json.Unmarshal(raw, &res) != nil || res.Thread == nil {
		return
	}
	applyRuntimeStatus(st, res.Thread.Status)
	if n := len(res.Thread.Turns); n > 0 {
		last := res.Thread.Turns[n-1]
		if id := strings.TrimSpace(last.ID); id != "" {
			st.LatestTurnID = id
		}
		if status := strings.TrimSpace(last.Status); status != "" {
			st.LatestTurnStatus = status
		}
		if !isNullOrEmptyRaw(last.Error) {
			trimmedErr := bytes.TrimSpace(last.Error)
			cp := make(json.RawMessage, len(trimmedErr))
			copy(cp, trimmedErr)
			st.LatestError = cp
		} else if strings.EqualFold(st.LatestTurnStatus, "completed") {
			st.LatestError = nil
		}
	}
}

func applyRuntimeStatus(st *LiveThreadState, raw json.RawMessage) {
	if st == nil || isNullOrEmptyRaw(raw) {
		return
	}
	var strStatus string
	if json.Unmarshal(raw, &strStatus) == nil {
		if s := strings.TrimSpace(strStatus); s != "" {
			st.RuntimeStatus = s
		}
		return
	}
	var objStatus struct {
		Type        string   `json:"type"`
		ActiveFlags []string `json:"activeFlags"`
	}
	if json.Unmarshal(raw, &objStatus) == nil {
		if s := strings.TrimSpace(objStatus.Type); s != "" {
			st.RuntimeStatus = s
		}
		if len(objStatus.ActiveFlags) > 0 {
			flags := make([]string, 0, len(objStatus.ActiveFlags))
			for _, f := range objStatus.ActiveFlags {
				if trimmed := strings.TrimSpace(f); trimmed != "" {
					flags = append(flags, trimmed)
				}
			}
			st.ActiveFlags = flags
		} else if !strings.EqualFold(st.RuntimeStatus, "active") {
			st.ActiveFlags = nil
		}
	}
}
