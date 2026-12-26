package connector

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"switchacc/internal/platform/credentialio"
	"switchacc/internal/platform/proc"
)

var (
	ErrConnectionClosed = errors.New("runtime connection closed")
	ErrClientClosed     = errors.New("oauth client is closed")
	ErrRPCTimeout       = errors.New("rpc request timed out")
)

var (
	reJSONToken   = regexp.MustCompile(`(?i)"(access_token|refresh_token|id_token)"\s*:\s*"[^"]*"`)
	reJWT         = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	reQuerySecret = regexp.MustCompile(`(?i)\b(code|state|code_challenge|code_verifier|access_token|refresh_token|id_token)=[^&\s"']+`)
	reBearer      = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]+=*`)
)

type JSONRPCError struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *JSONRPCError) Error() string {
	if e == nil {
		return ""
	}
	if strings.TrimSpace(e.Message) != "" {
		return fmt.Sprintf("Codex RPC error (code %d): %s", e.Code, e.Message)
	}
	return fmt.Sprintf("Codex RPC error (code %d)", e.Code)
}

type JSONRPCRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type JSONRPCResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *JSONRPCError   `json:"error,omitempty"`
}

type LoginCompletedParams struct {
	Success bool    `json:"success"`
	LoginID *string `json:"loginId"`
	Error   *string `json:"error"`
}

type StartLoginResult struct {
	Type    string `json:"type"`
	LoginID string `json:"loginId"`
	AuthURL string `json:"authUrl"`
}

type OAuthClientConfig struct {
	CodexExePath  string
	CandidateHome string
	RPCTimeout    time.Duration
	Reader        io.Reader
	Writer        io.Writer
	Closer        io.Closer
}

type OAuthClient interface {
	CancelLogin(ctx context.Context, loginID string) error
	Close() error
	Initialize(ctx context.Context) error
	ReadAccount(ctx context.Context) (string, string, error)
	StartLogin(ctx context.Context) (*StartLoginResult, error)
	WaitForLoginCompleted(ctx context.Context, loginID string) (*LoginCompletedParams, error)
}

type StderrProvider interface {
	LastStderrSummary() string
}

type incomingEnvelope struct {
	ID     *int64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *JSONRPCError   `json:"error"`
}

type notif struct {
	Method string `json:"method"`
	Params any    `json:"params"`
}

type accountReadResult struct {
	Account *struct {
		Type          string  `json:"type"`
		Email         *string `json:"email"`
		PlanType      *string `json:"planType"`
		WorkspaceName *string `json:"workspaceName"`
	} `json:"account"`
	RequiresOpenaiAuth bool `json:"requiresOpenaiAuth"`
}

type stderrRingBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (b *stderrRingBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		b.limit = 4096
	}
	if len(p) >= b.limit {
		b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		return len(p), nil
	}
	if len(b.buf)+len(p) > b.limit {
		drop := len(b.buf) + len(p) - b.limit
		b.buf = append(b.buf[drop:], p...)
	} else {
		b.buf = append(b.buf, p...)
	}
	return len(p), nil
}

func (b *stderrRingBuffer) Summary() string {
	b.mu.Lock()
	raw := string(b.buf)
	b.mu.Unlock()
	return SanitizeDiagnosticText(raw)
}

func SanitizeDiagnosticText(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	s = reJSONToken.ReplaceAllString(s, `"$1":"[REDACTED]"`)
	s = reJWT.ReplaceAllString(s, "[REDACTED_JWT]")
	s = reQuerySecret.ReplaceAllString(s, "$1=[REDACTED]")
	s = reBearer.ReplaceAllString(s, "Bearer [REDACTED]")

	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteRune(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

type oauthClient struct {
	cmd              *exec.Cmd
	procTree         *proc.ProcessTree
	isChild          bool
	candidateHome    string
	stdinWriter      *bufio.Writer
	writeMu          sync.Mutex
	closer           io.Closer
	seq              int64
	pendingMu        sync.Mutex
	pending          map[int64]chan *JSONRPCResponse
	notifyMu         sync.Mutex
	completedWaiters map[string]chan *LoginCompletedParams
	recentCompleted  map[string]*LoginCompletedParams
	closed           chan struct{}
	closeOnce        sync.Once
	stderrBuf        *stderrRingBuffer
	stderrDone       chan struct{}
	rpcTimeout       time.Duration
}

func NewOAuthClient(cfg OAuthClientConfig) (OAuthClient, error) {
	timeout := cfg.RPCTimeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}

	c := &oauthClient{
		candidateHome:    strings.TrimSpace(cfg.CandidateHome),
		pending:          make(map[int64]chan *JSONRPCResponse),
		completedWaiters: make(map[string]chan *LoginCompletedParams),
		recentCompleted:  make(map[string]*LoginCompletedParams),
		closed:           make(chan struct{}),
		stderrBuf:        &stderrRingBuffer{limit: 4096},
		rpcTimeout:       timeout,
	}

	if cfg.Reader != nil && cfg.Writer != nil {
		c.stdinWriter = bufio.NewWriter(cfg.Writer)
		c.closer = cfg.Closer
		go c.readLoop(cfg.Reader)
		return c, nil
	}

	if c.candidateHome == "" {
		return nil, errors.New("missing candidate home directory for oauth isolation")
	}
	exePath := strings.TrimSpace(cfg.CodexExePath)
	if exePath == "" {
		return nil, errors.New("missing codex executable path")
	}
	if !strings.EqualFold(filepath.Ext(exePath), ".exe") {
		return nil, fmt.Errorf("%w: %s", ErrScriptWrapperNotDirect, exePath)
	}

	cleanHome := filepath.Clean(c.candidateHome)
	c.candidateHome = cleanHome
	if err := credentialio.PrivateDir(cleanHome); err != nil {
		return nil, fmt.Errorf("create candidate home (%s): %w", cleanHome, err)
	}
	configPath := filepath.Join(cleanHome, "config.toml")
	_ = credentialio.Write(configPath, []byte("cli_auth_credentials_store = \"file\"\n"))

	cmd := exec.Command(exePath, "app-server", "--stdio", "-c", `cli_auth_credentials_store="file"`)
	proc.ConfigureHiddenCommand(cmd)

	baseEnv := os.Environ()
	env := make([]string, 0, len(baseEnv)+2)
	for _, kv := range baseEnv {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "CODEX_HOME=") ||
			strings.HasPrefix(upper, "CODEX_CLI_AUTH_CREDENTIALS_STORE=") ||
			strings.HasPrefix(upper, "OPENAI_API_KEY=") ||
			strings.HasPrefix(upper, "CODEX_API_KEY=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "CODEX_HOME="+cleanHome)
	env = append(env, "CODEX_CLI_AUTH_CREDENTIALS_STORE=file")
	cmd.Env = env

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open stdin pipe: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		return nil, fmt.Errorf("open stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdinPipe.Close()
		_ = stdoutPipe.Close()
		return nil, fmt.Errorf("open stderr pipe: %w", err)
	}

	tree, err := proc.StartInProcessTree(cmd)
	if err != nil {
		_ = stdinPipe.Close()
		_ = stdoutPipe.Close()
		_ = stderrPipe.Close()
		return nil, fmt.Errorf("spawn codex app-server (%s): %w", filepath.Base(exePath), err)
	}

	c.cmd = cmd
	c.procTree = tree
	c.isChild = true
	c.stdinWriter = bufio.NewWriter(stdinPipe)
	c.closer = stdinPipe
	c.stderrDone = make(chan struct{})

	go func() {
		defer close(c.stderrDone)
		drainStderr(stderrPipe, c.stderrBuf)
	}()
	go c.readLoop(stdoutPipe)
	return c, nil
}

func drainStderr(r io.Reader, dst io.Writer) {
	if r == nil || dst == nil {
		return
	}
	buf := make([]byte, 4096)
	_, _ = io.CopyBuffer(dst, r, buf)
}

func (c *oauthClient) LastStderrSummary() string {
	if c == nil || c.stderrBuf == nil {
		return ""
	}
	return c.stderrBuf.Summary()
}

func (c *oauthClient) readLoop(r io.Reader) {
	defer c.Close()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		c.handleIncomingLine(line)
	}
}

func (c *oauthClient) handleIncomingLine(line []byte) {
	var env incomingEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return
	}

	// Response to our request
	if env.ID != nil && env.Method == "" {
		c.pendingMu.Lock()
		ch, ok := c.pending[*env.ID]
		if ok {
			delete(c.pending, *env.ID)
		}
		c.pendingMu.Unlock()
		if ok {
			ch <- &JSONRPCResponse{
				ID:     *env.ID,
				Result: env.Result,
				Error:  env.Error,
			}
			close(ch)
		}
		return
	}

	// Server request expecting a response (unsupported during OAuth)
	if env.ID != nil && env.Method != "" {
		resp := JSONRPCResponse{
			ID: *env.ID,
			Error: &JSONRPCError{
				Code:    -32601,
				Message: fmt.Sprintf("unsupported server request: %s", env.Method),
			},
		}
		if payload, err := json.Marshal(resp); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = c.writeFrame(ctx, payload)
			cancel()
		}
		return
	}

	// Notification
	if env.Method == "account/login/completed" {
		var params LoginCompletedParams
		if err := json.Unmarshal(env.Params, &params); err == nil {
			c.handleLoginCompletedNotification(&params)
		}
	}
}

func (c *oauthClient) handleLoginCompletedNotification(params *LoginCompletedParams) {
	if params == nil {
		return
	}
	key := ""
	if params.LoginID != nil {
		key = *params.LoginID
	}

	c.notifyMu.Lock()
	defer c.notifyMu.Unlock()

	if ch, ok := c.completedWaiters[key]; ok {
		delete(c.completedWaiters, key)
		select {
		case ch <- params:
		default:
		}
		return
	}
	if key != "" {
		c.recentCompleted[key] = params
	}
	if ch, ok := c.completedWaiters[""]; ok {
		delete(c.completedWaiters, "")
		select {
		case ch <- params:
		default:
		}
	}
}

func (c *oauthClient) sendRequest(ctx context.Context, method string, params any) (*JSONRPCResponse, error) {
	select {
	case <-c.closed:
		return nil, ErrClientClosed
	default:
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.rpcTimeout)
		defer cancel()
	}

	id := atomic.AddInt64(&c.seq, 1)
	req := JSONRPCRequest{
		ID:     id,
		Method: method,
		Params: params,
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	respCh := make(chan *JSONRPCResponse, 1)
	c.pendingMu.Lock()
	c.pending[id] = respCh
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	if err := c.writeFrame(ctx, payload); err != nil {
		return nil, err
	}

	select {
	case resp, ok := <-respCh:
		if !ok || resp == nil {
			return nil, ErrConnectionClosed
		}
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp, nil
	case <-c.closed:
		return nil, ErrConnectionClosed
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ErrRPCTimeout
		}
		return nil, ctx.Err()
	}
}

func (c *oauthClient) sendNotification(ctx context.Context, method string, params any) error {
	payload, err := json.Marshal(notif{Method: method, Params: params})
	if err != nil {
		return fmt.Errorf("marshal notification: %w", err)
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.rpcTimeout)
		defer cancel()
	}
	return c.writeFrame(ctx, payload)
}

func (c *oauthClient) writeFrame(ctx context.Context, payload []byte) error {
	done := make(chan error, 1)
	go func() {
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
		select {
		case <-c.closed:
			done <- ErrClientClosed
			return
		default:
		}
		if _, err := c.stdinWriter.Write(payload); err != nil {
			done <- err
			return
		}
		if err := c.stdinWriter.WriteByte('\n'); err != nil {
			done <- err
			return
		}
		done <- c.stdinWriter.Flush()
	}()

	select {
	case err := <-done:
		return err
	case <-c.closed:
		return ErrClientClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *oauthClient) Initialize(ctx context.Context) error {
	params := map[string]any{
		"clientInfo": map[string]any{
			"name":    "switchacc",
			"version": "1.0.0",
		},
	}
	resp, err := c.sendRequest(ctx, "initialize", params)
	if err != nil {
		return fmt.Errorf("initialize rpc: %w", err)
	}
	if c.candidateHome != "" && len(resp.Result) > 0 {
		var initRes struct {
			CodexHome string `json:"codexHome"`
		}
		if json.Unmarshal(resp.Result, &initRes) == nil && strings.TrimSpace(initRes.CodexHome) != "" {
			if !sameDirectory(initRes.CodexHome, c.candidateHome) {
				return errors.New("Codex runtime did not confirm isolated candidate home")
			}
		}
	}
	if err := c.sendNotification(ctx, "initialized", map[string]any{}); err != nil {
		return fmt.Errorf("send initialized notification: %w", err)
	}
	return nil
}

func (c *oauthClient) StartLogin(ctx context.Context) (*StartLoginResult, error) {
	resp, err := c.sendRequest(ctx, "account/login/start", map[string]any{
		"type": "chatgpt",
	})
	if err != nil {
		return nil, fmt.Errorf("start login rpc: %w", err)
	}
	var out StartLoginResult
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return nil, fmt.Errorf("decode start login result: %w", err)
	}
	if strings.TrimSpace(out.LoginID) == "" || strings.TrimSpace(out.AuthURL) == "" {
		return nil, errors.New("incomplete login start response: missing loginId or authUrl")
	}
	if _, err := url.Parse(out.AuthURL); err != nil {
		return nil, fmt.Errorf("decode start login result: %w", err)
	}
	return &out, nil
}

func (c *oauthClient) WaitForLoginCompleted(ctx context.Context, loginID string) (*LoginCompletedParams, error) {
	c.notifyMu.Lock()
	if existing, ok := c.recentCompleted[loginID]; ok {
		delete(c.recentCompleted, loginID)
		c.notifyMu.Unlock()
		return existing, nil
	}
	ch := make(chan *LoginCompletedParams, 1)
	c.completedWaiters[loginID] = ch
	c.notifyMu.Unlock()

	defer func() {
		c.notifyMu.Lock()
		if cur, ok := c.completedWaiters[loginID]; ok && cur == ch {
			delete(c.completedWaiters, loginID)
		}
		c.notifyMu.Unlock()
	}()

	select {
	case params := <-ch:
		return params, nil
	case <-c.closed:
		return nil, ErrConnectionClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *oauthClient) ReadAccount(ctx context.Context) (string, string, error) {
	resp, err := c.sendRequest(ctx, "account/read", map[string]any{
		"refreshToken": false,
	})
	if err != nil {
		return "", "", fmt.Errorf("read account rpc: %w", err)
	}
	return parseAccountRead(resp.Result)
}
func parseAccountRead(raw json.RawMessage) (string, string, error) {
	var res accountReadResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", "", fmt.Errorf("decode account read result: %w", err)
	}
	if res.Account == nil || res.Account.Type != "chatgpt" {
		return "", "", errors.New("unsupported or unauthenticated account")
	}
	email := ""
	if res.Account.Email != nil {
		email = strings.TrimSpace(*res.Account.Email)
	}
	planType := ""
	if res.Account.PlanType != nil {
		planType = strings.TrimSpace(*res.Account.PlanType)
	}
	if email == "" {
		return "", "", errors.New("unsupported or unauthenticated account")
	}
	return email, planType, nil
}

func (c *oauthClient) CancelLogin(ctx context.Context, loginID string) error {
	resp, err := c.sendRequest(ctx, "account/login/cancel", map[string]any{
		"loginId": loginID,
	})
	if err != nil {
		return fmt.Errorf("cancel login rpc: %w", err)
	}
	if len(resp.Result) > 0 {
		var cancelRes struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(resp.Result, &cancelRes); err != nil {
			return errors.New("invalid login cancellation response")
		}
	}
	return nil
}

func (c *oauthClient) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)

		c.pendingMu.Lock()
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()

		if c.closer != nil {
			_ = c.closer.Close()
		}

		if c.isChild && c.cmd != nil && c.cmd.Process != nil {
			waitDone := make(chan struct{})
			go func() {
				_ = c.cmd.Wait()
				close(waitDone)
			}()

			timer := time.NewTimer(2 * time.Second)
			select {
			case <-waitDone:
				timer.Stop()
			case <-timer.C:
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				if c.procTree != nil {
					_ = c.procTree.Terminate(ctx)
				} else {
					_ = proc.TerminatePID(ctx, c.cmd.Process.Pid)
				}
				cancel()
				<-waitDone
			}
		}

		if c.procTree != nil {
			_ = c.procTree.Close()
		}
	})
	return nil
}

func sameDirectory(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return os.SameFile(ia, ib)
}
