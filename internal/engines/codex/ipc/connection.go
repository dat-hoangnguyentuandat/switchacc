package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"
)

type PipeDialerFunc func(ctx context.Context) (io.ReadWriteCloser, error)

var defaultPipeDialer PipeDialerFunc

type frameResult struct {
	data []byte
	err  error
}

type Connection struct {
	handle    io.ReadWriteCloser
	writeMu   sync.Mutex
	mu        sync.Mutex
	requests  map[string]chan frameResult
	snapshots map[string]chan frameResult
	done      chan struct{}
	readDone  chan struct{}
	err       error
}

func newConnection(handle io.ReadWriteCloser) *Connection {
	c := &Connection{
		handle:    handle,
		requests:  make(map[string]chan frameResult),
		snapshots: make(map[string]chan frameResult),
		done:      make(chan struct{}),
		readDone:  make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *Connection) fail(err error) {
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return
	default:
	}
	if err == nil {
		err = io.EOF
	}
	c.err = err
	close(c.done)
	reqs := c.requests
	snaps := c.snapshots
	c.requests = make(map[string]chan frameResult)
	c.snapshots = make(map[string]chan frameResult)
	c.mu.Unlock()

	if c.handle != nil {
		_ = c.handle.Close()
	}
	for _, ch := range reqs {
		select {
		case ch <- frameResult{err: err}:
		default:
		}
	}
	for _, ch := range snaps {
		select {
		case ch <- frameResult{err: err}:
		default:
		}
	}
}

func (c *Connection) connectionError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	return io.EOF
}

func (c *Connection) readLoop() {
	defer close(c.readDone)
	for {
		frame, err := ReadFrame(c.handle)
		if err != nil {
			c.fail(err)
			return
		}

		var probe struct {
			Type      string `json:"type"`
			RequestID string `json:"requestId"`
			Method    string `json:"method"`
			Params    struct {
				ConversationID string `json:"conversationId"`
			} `json:"params"`
		}
		if err := json.Unmarshal(frame, &probe); err != nil {
			continue
		}

		if probe.Type == "client-discovery-request" && probe.RequestID != "" {
			reqID := probe.RequestID
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = c.write(ctx, map[string]any{
					"type":      "response",
					"requestId": reqID,
					"canHandle": false,
				})
			}()
			continue
		}

		if probe.RequestID != "" {
			c.mu.Lock()
			ch, ok := c.requests[probe.RequestID]
			if ok {
				delete(c.requests, probe.RequestID)
			}
			c.mu.Unlock()
			if ok {
				select {
				case ch <- frameResult{data: frame}:
				default:
				}
				continue
			}
		}

		if probe.Method == "thread-stream-state-changed" && probe.Params.ConversationID != "" {
			c.mu.Lock()
			ch, ok := c.snapshots[probe.Params.ConversationID]
			if ok {
				delete(c.snapshots, probe.Params.ConversationID)
			}
			c.mu.Unlock()
			if ok {
				select {
				case ch <- frameResult{data: frame}:
				default:
				}
			}
		}
	}
}

func (c *Connection) write(ctx context.Context, msg any) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	select {
	case <-c.done:
		return c.connectionError()
	default:
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- WriteFrame(c.handle, payload)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			c.fail(err)
			return err
		}
		return nil
	case <-c.done:
		return c.connectionError()
	case <-ctx.Done():
		c.fail(ctx.Err())
		return ctx.Err()
	}
}

func (c *Connection) register(isSnapshot bool, key string) (chan frameResult, func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.done:
		return nil, nil, c.connectionError()
	default:
	}
	table := c.requests
	if isSnapshot {
		table = c.snapshots
	}
	if _, exists := table[key]; exists {
		return nil, nil, errors.New("duplicate IPC waiter")
	}
	ch := make(chan frameResult, 1)
	table[key] = ch
	cleanup := func() {
		c.mu.Lock()
		if cur, ok := table[key]; ok && cur == ch {
			delete(table, key)
		}
		c.mu.Unlock()
	}
	return ch, cleanup, nil
}

func (c *Connection) request(ctx context.Context, env IpcRequestEnvelope, timeout time.Duration) (IpcResponseEnvelope, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ch, cleanup, err := c.register(false, env.RequestID)
	if err != nil {
		return IpcResponseEnvelope{}, err
	}
	defer cleanup()

	if err := c.write(reqCtx, env); err != nil {
		return IpcResponseEnvelope{}, err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-ch:
		if res.err != nil {
			return IpcResponseEnvelope{}, res.err
		}
		var resp IpcResponseEnvelope
		if err := json.Unmarshal(res.data, &resp); err != nil {
			return IpcResponseEnvelope{}, err
		}
		return resp, nil
	case <-c.done:
		return IpcResponseEnvelope{}, c.connectionError()
	case <-reqCtx.Done():
		return IpcResponseEnvelope{}, reqCtx.Err()
	case <-timer.C:
		return IpcResponseEnvelope{}, context.DeadlineExceeded
	}
}

type Client struct {
	ctx      context.Context
	dialer   PipeDialerFunc
	mu       sync.Mutex
	conn     *Connection
	clientID string
	closed   bool
	done     chan struct{}
}

func NewClient(ctx context.Context, dialer PipeDialerFunc) *Client {
	if ctx == nil {
		ctx = context.Background()
	}
	if dialer == nil {
		dialer = defaultPipeDialer
	}
	c := &Client{
		ctx:    ctx,
		dialer: dialer,
		done:   make(chan struct{}),
	}
	go func() {
		select {
		case <-ctx.Done():
			_ = c.Close()
		case <-c.done:
		}
	}()
	return c
}

func (c *Client) OpenSession(ctx context.Context) (*Session, error) {
	if ctx == nil {
		ctx = c.ctx
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("ipc client closed")
	}
	if c.conn != nil {
		select {
		case <-c.conn.done:
			c.conn = nil
			c.clientID = ""
		default:
			sess := &Session{
				client:     c,
				connection: c.conn,
				clientID:   c.clientID,
			}
			c.mu.Unlock()
			return sess, nil
		}
	}
	dialer := c.dialer
	c.mu.Unlock()

	if dialer == nil {
		return nil, errors.New("nil pipe dialer")
	}
	handle, err := dialer(ctx)
	if err != nil {
		return nil, err
	}
	if handle == nil {
		return nil, errors.New("nil pipe handle")
	}

	conn := newConnection(handle)
	initCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopCancel := context.AfterFunc(initCtx, func() {
		conn.fail(initCtx.Err())
	})

	reqID := uuid.NewString()
	resp, err := conn.request(initCtx, IpcRequestEnvelope{
		Type:      "request",
		RequestID: reqID,
		Version:   1,
		Method:    "initialize",
		Params:    InitializeParams{ClientType: "cli"},
		TimeoutMs: 5000,
	}, 5*time.Second)
	stopCancel()
	if err != nil {
		conn.fail(err)
		return nil, err
	}
	if resp.ResultType != "" && resp.ResultType != "success" && resp.Error != "" {
		conn.fail(errors.New("IPC initialize rejected"))
		return nil, errors.New("IPC initialize rejected")
	}
	var initRes InitializeResult
	if err := json.Unmarshal(resp.Result, &initRes); err != nil {
		conn.fail(err)
		return nil, err
	}
	if initRes.ClientID == "" {
		conn.fail(errors.New("empty IPC client ID"))
		return nil, errors.New("empty IPC client ID")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		conn.fail(errors.New("ipc client closed"))
		return nil, errors.New("ipc client closed")
	}
	if c.conn != nil {
		c.conn.fail(errors.New("connection replaced"))
	}
	c.conn = conn
	c.clientID = initRes.ClientID
	return &Session{
		client:     c,
		connection: conn,
		clientID:   initRes.ClientID,
	}, nil
}

func (c *Client) ResetConnection() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		c.conn.fail(errors.New("connection reset"))
		c.conn = nil
		c.clientID = ""
	}
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	close(c.done)
	if c.conn != nil {
		c.conn.fail(errors.New("ipc client closed"))
		c.conn = nil
		c.clientID = ""
	}
	return nil
}
