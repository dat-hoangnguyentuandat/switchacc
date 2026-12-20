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
)

type Client struct {
	codexHome        string
	metaPathOverride string
	dialFn           func(context.Context, string) (net.Conn, error)
	seq              atomic.Uint64
	mu               sync.Mutex
	activeConns      map[net.Conn]struct{}
}

// NewClient creates a control-plane client for the Codex broker associated with codexHome.
func NewClient(codexHome string) *Client {
	return &Client{
		codexHome:   NormalizeCodexHome(codexHome),
		dialFn:      DialControl,
		activeConns: make(map[net.Conn]struct{}),
	}
}

func (c *Client) readSessionMeta() (ActiveSessionMeta, bool, error) {
	if p := strings.TrimSpace(c.metaPathOverride); p != "" {
		return ReadActiveSessionFromPath(p)
	}
	return ReadActiveSession(c.codexHome)
}

func (c *Client) trackConn(conn net.Conn) {
	if conn == nil {
		return
	}
	c.mu.Lock()
	if c.activeConns == nil {
		c.activeConns = make(map[net.Conn]struct{})
	}
	c.activeConns[conn] = struct{}{}
	c.mu.Unlock()
}

func (c *Client) untrackConn(conn net.Conn) {
	if conn == nil {
		return
	}
	c.mu.Lock()
	delete(c.activeConns, conn)
	c.mu.Unlock()
}

func (c *Client) DialActiveSession(ctx context.Context) (net.Conn, ActiveSessionMeta, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	meta, ok, err := c.readSessionMeta()
	if err != nil {
		return nil, ActiveSessionMeta{}, err
	}
	if !ok {
		return nil, ActiveSessionMeta{}, ErrNoActiveSession
	}
	dial := c.dialFn
	if dial == nil {
		dial = DialControl
	}
	conn, err := dial(ctx, meta.ControlAddr)
	if err != nil {
		return nil, ActiveSessionMeta{}, fmt.Errorf("%w: %v", ErrBrokerUnavailable, err)
	}
	c.trackConn(conn)
	return conn, meta, nil
}

func (c *Client) closeTrackedConn(conn net.Conn) {
	if conn == nil {
		return
	}
	c.untrackConn(conn)
	_ = conn.Close()
}

func (c *Client) ResetConnection() {
	c.mu.Lock()
	conns := make([]net.Conn, 0, len(c.activeConns))
	for conn := range c.activeConns {
		conns = append(conns, conn)
		delete(c.activeConns, conn)
	}
	c.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

func (c *Client) Close() error {
	c.ResetConnection()
	return nil
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	conn, meta, err := c.DialActiveSession(ctx)
	if err != nil {
		return err
	}
	defer c.closeTrackedConn(conn)

	if dl, hasDL := ctx.Deadline(); hasDL {
		_ = conn.SetDeadline(dl)
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	var rawParams json.RawMessage
	if params != nil {
		rawParams, err = json.Marshal(params)
		if err != nil {
			return err
		}
	}

	req := ControlRequest{
		ID:     fmt.Sprintf("req-%d", c.seq.Add(1)),
		Token:  meta.Token,
		Method: method,
		Params: rawParams,
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err := writeJSONLLine(nil, conn, rawReq); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}

	reader := bufio.NewReaderSize(conn, 64*1024)
	line, err := readJSONLLine(reader)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}

	var resp ControlResponse
	if err := json.Unmarshal(bytes.TrimSpace(line), &resp); err != nil {
		return fmt.Errorf("decode broker response (%s): %w", method, err)
	}
	if resp.Error != nil {
		switch resp.Error.Code {
		case "unauthorized":
			return fmt.Errorf("%w: %s", ErrUnauthorized, resp.Error.Message)
		case "not_initialized":
			return fmt.Errorf("%w: %s", ErrNotInitialized, resp.Error.Message)
		default:
			return fmt.Errorf("broker %s error (%s): %s", method, resp.Error.Code, resp.Error.Message)
		}
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("decode broker %s result: %w", method, err)
		}
	}
	return nil
}

func (c *Client) Ping(ctx context.Context) (PingResult, error) {
	var res PingResult
	err := c.call(ctx, MethodPing, nil, &res)
	return res, err
}

func (c *Client) AccountRead(ctx context.Context) (AccountReadResult, error) {
	var res AccountReadResult
	err := c.call(ctx, MethodAccountRead, nil, &res)
	return res, err
}

// WaitReadyAndVerifyAccount polls the broker until initialized and (if expectedEmail != "")
// verifies that the active Codex runtime account matches expectedEmail.
func (c *Client) WaitReadyAndVerifyAccount(ctx context.Context, expectedEmail string, timeout time.Duration, isDesktopAlive func() (bool, int)) (PingResult, AccountReadResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.Now().Add(timeout)
	expected := strings.TrimSpace(expectedEmail)

	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			return PingResult{}, AccountReadResult{}, err
		}
		if isDesktopAlive != nil {
			if alive, pid := isDesktopAlive(); !alive {
				return PingResult{}, AccountReadResult{}, fmt.Errorf("%w: pid=%d", ErrDesktopExitedEarly, pid)
			}
		}

		rem := time.Until(deadline)
		if rem <= 0 {
			if lastErr != nil {
				return PingResult{}, AccountReadResult{}, fmt.Errorf("codex broker readiness timed out after %s: %w", timeout, lastErr)
			}
			return PingResult{}, AccountReadResult{}, fmt.Errorf("codex broker readiness timed out after %s", timeout)
		}

		pingTimeout := 2 * time.Second
		if rem < pingTimeout {
			pingTimeout = rem
		}
		pingCtx, pingCancel := context.WithTimeout(ctx, pingTimeout)
		ping, err := c.Ping(pingCtx)
		pingCancel()
		if err == nil && ping.OK && ping.Initialized {
			if expected == "" {
				return ping, AccountReadResult{}, nil
			}
			accRem := time.Until(deadline)
			if accRem > 5*time.Second {
				accRem = 5 * time.Second
			}
			if accRem <= 0 {
				accRem = 500 * time.Millisecond
			}
			accCtx, accCancel := context.WithTimeout(ctx, accRem)
			acc, accErr := c.AccountRead(accCtx)
			accCancel()
			if accErr == nil {
				actual := strings.TrimSpace(acc.Email)
				if actual == "" {
					lastErr = fmt.Errorf("%w: runtime account email empty", ErrAccountMismatch)
				} else if strings.EqualFold(actual, expected) {
					return ping, acc, nil
				} else {
					return ping, acc, fmt.Errorf("%w: expected %q, got %q", ErrAccountMismatch, expected, actual)
				}
			} else {
				lastErr = accErr
			}
		} else if err != nil {
			lastErr = err
		}

		sleepDur := 250 * time.Millisecond
		if rem := time.Until(deadline); rem < sleepDur {
			sleepDur = rem
		}
		if sleepDur <= 0 {
			continue
		}
		timer := time.NewTimer(sleepDur)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return PingResult{}, AccountReadResult{}, ctx.Err()
		}
	}
}

func (c *Client) SnapshotThreads(ctx context.Context, threadIDs []string) (SnapshotResult, error) {
	var res SnapshotResult
	err := c.call(ctx, MethodSnapshot, SnapshotParams{ThreadIDs: threadIDs}, &res)
	if res.Threads == nil {
		res.Threads = make(map[string]LiveThreadState)
	}
	return res, err
}

func (c *Client) WaitThreadLoaded(ctx context.Context, threadID string, timeout time.Duration) (WaitThreadLoadedResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
	defer cancel()

	tid := strings.TrimSpace(threadID)
	var res WaitThreadLoadedResult
	err := c.call(callCtx, MethodWaitThreadLoaded, WaitThreadLoadedParams{
		ThreadID:  tid,
		TimeoutMS: int(timeout.Milliseconds()),
	}, &res)
	if err != nil {
		return WaitThreadLoadedResult{}, err
	}
	if !res.Loaded {
		return res, fmt.Errorf("%w: thread=%s", ErrThreadLoadTimeout, tid)
	}
	return res, nil
}

func (c *Client) StartTurn(ctx context.Context, threadID, expectedTurnID, prompt string) (StartTurnResult, error) {
	var res StartTurnResult
	err := c.call(ctx, MethodStartTurn, StartTurnParams{
		ThreadID:       strings.TrimSpace(threadID),
		ExpectedTurnID: strings.TrimSpace(expectedTurnID),
		Prompt:         prompt,
	}, &res)
	return res, err
}

func (c *Client) SubscribeEvents(ctx context.Context, onEvent func(BrokerEvent)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	conn, meta, err := c.DialActiveSession(ctx)
	if err != nil {
		return err
	}
	defer c.closeTrackedConn(conn)

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	req := ControlRequest{
		ID:     fmt.Sprintf("sub-%d", c.seq.Add(1)),
		Token:  meta.Token,
		Method: MethodSubscribeEvents,
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err := writeJSONLLine(nil, conn, rawReq); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}

	reader := bufio.NewReaderSize(conn, 64*1024)
	ackLine, err := readJSONLLine(reader)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	var ack ControlResponse
	if err := json.Unmarshal(bytes.TrimSpace(ackLine), &ack); err != nil {
		return fmt.Errorf("decode subscribe_events ack: %w", err)
	}
	if ack.Error != nil {
		if ack.Error.Code == "unauthorized" {
			return fmt.Errorf("%w: %s", ErrUnauthorized, ack.Error.Message)
		}
		return fmt.Errorf("broker subscribe_events error (%s): %s", ack.Error.Code, ack.Error.Message)
	}

	for {
		line, err := readJSONLLine(reader)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var env controlEventEnvelope
		if json.Unmarshal(trimmed, &env) == nil && env.Event.Method != "" {
			if onEvent != nil {
				onEvent(env.Event)
			}
		}
	}
}
