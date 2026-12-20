package manager

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/codex/connector"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
	"switchacc/internal/platform/credentialio"
	"switchacc/internal/platform/paths"
)

type LoginResult struct {
	AttemptID string
	Email     string
	AccountID string
	Stage     string
	Err       error
	ErrorCode string
	Retryable bool
}

type AttemptSnapshot struct {
	LoginResult LoginResult
	AuthURL     string
	Sequence    uint64
}

type OAuthAttempt struct {
	workerDone        chan struct{}
	cleanupMu         sync.Mutex
	AttemptID         string
	Mode              string
	ExpectedEmail     string
	ExpectedAccountID string
	ExpectedRevision  uint64
	CandidateAuthPath string
	CandidateHome     string
	LoginID           string
	AuthURL           string
	StartTime         time.Time
	DoneChan          chan LoginResult
	CancelFn          context.CancelFunc
	mu                sync.Mutex
	stage             string
	committed         bool
	canceled          bool
	failed            bool
	client            connector.OAuthClient
	rawAuthData       []byte
	planType          string
	resolvedMail      string
	resolvedID        string
	lastError         error
	saveFailedAt      time.Time
	retryTimer        *time.Timer
	latest            AttemptSnapshot
	subscribers       map[chan AttemptSnapshot]struct{}
}

func (a *OAuthAttempt) GetStage() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stage
}

func (a *OAuthAttempt) IsCommitted() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.committed
}

func (a *OAuthAttempt) IsCanceled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.canceled
}

func (a *OAuthAttempt) IsFailed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.failed
}

func (a *OAuthAttempt) Snapshot() AttemptSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.latest
}

func (a *OAuthAttempt) Subscribe() (<-chan AttemptSnapshot, func()) {
	ch := make(chan AttemptSnapshot, 16)
	a.mu.Lock()
	if a.subscribers == nil {
		a.subscribers = make(map[chan AttemptSnapshot]struct{})
	}
	a.subscribers[ch] = struct{}{}
	latest := a.latest
	a.mu.Unlock()

	if latest.Sequence > 0 {
		ch <- latest
	}

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			a.mu.Lock()
			delete(a.subscribers, ch)
			close(ch)
			a.mu.Unlock()
		})
	}
	return ch, unsub
}

func (a *OAuthAttempt) publish(res LoginResult, authURL string) {
	a.mu.Lock()
	a.stage = res.Stage
	if authURL != "" {
		a.AuthURL = authURL
	}
	a.latest = AttemptSnapshot{
		LoginResult: res,
		AuthURL:     a.AuthURL,
		Sequence:    a.latest.Sequence + 1,
	}
	snap := a.latest
	subs := make([]chan AttemptSnapshot, 0, len(a.subscribers))
	for ch := range a.subscribers {
		subs = append(subs, ch)
	}
	a.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- snap:
		default:
		}
	}
}

type OAuthManager interface {
	BeginLogin(ctx context.Context, mode, expectedEmail, expectedAccountID string) (*OAuthAttempt, error)
	CancelActiveLogin() error
	Close() error
	GetActiveAttempt() *OAuthAttempt
	IsAttemptActive() bool
	RetrySave(ctx context.Context, attemptID string) error
}

type OAuthManagerConfig struct {
	Store                store.AccountStore
	RuntimeBaseDir       string
	CodexExePath         string
	CodexExeFinder       func() (string, error)
	CodexCandidateFinder func() []connector.CodexBinaryCandidate
	MSIXStager           func(context.Context) (connector.CodexBinaryCandidate, error)
	DiagLogPath          string
	ClientFactory        func(connector.OAuthClientConfig) (connector.OAuthClient, error)
	AttemptTimeout       time.Duration
	SaveRetryTTL         time.Duration
	Gate                 *model.Coordinator
}

type oauthManager struct {
	store                store.AccountStore
	runtimeBaseDir       string
	codexExePath         string
	codexExeFinder       func() (string, error)
	codexCandidateFinder func() []connector.CodexBinaryCandidate
	msixStager           func(context.Context) (connector.CodexBinaryCandidate, error)
	diagLogPath          string
	clientFactory        func(connector.OAuthClientConfig) (connector.OAuthClient, error)
	attemptTimeout       time.Duration
	saveRetryTTL         time.Duration
	gate                 *model.Coordinator
	mu                   sync.Mutex
	activeAttempt        *OAuthAttempt
	attempts             map[string]*OAuthAttempt
	closed               bool
	workers              sync.WaitGroup
}

func NewOAuthManager(cfg OAuthManagerConfig) (OAuthManager, error) {
	if cfg.Store == nil {
		return nil, errors.New("missing account store")
	}
	baseDir := strings.TrimSpace(cfg.RuntimeBaseDir)
	if baseDir == "" {
		baseDir = filepath.Join(cfg.Store.GetStoreDir(), ".runtime", "oauth")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := credentialio.PrivateDir(absBase); err != nil {
		return nil, err
	}

	timeout := cfg.AttemptTimeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	retryTTL := cfg.SaveRetryTTL
	if retryTTL <= 0 {
		retryTTL = 2 * time.Minute
	}
	candFinder := cfg.CodexCandidateFinder
	if candFinder == nil {
		candFinder = func() []connector.CodexBinaryCandidate {
			return connector.FindCodexBinaryCandidates()
		}
	}
	msixStager := cfg.MSIXStager
	if msixStager == nil {
		msixStager = func(ctx context.Context) (connector.CodexBinaryCandidate, error) {
			_ = paths.CodexStagedBinCacheDir()
			staged, src, err := connector.StageMSIXCodexBinary(ctx, "")
			if err != nil {
				return connector.CodexBinaryCandidate{}, err
			}
			return connector.CodexBinaryCandidate{Path: staged, Source: src}, nil
		}
	}
	clientFactory := cfg.ClientFactory
	if clientFactory == nil {
		clientFactory = connector.NewOAuthClient
	}
	gate := cfg.Gate
	if gate == nil {
		gate = &model.Coordinator{}
	}

	return &oauthManager{
		store:                cfg.Store,
		runtimeBaseDir:       absBase,
		codexExePath:         strings.TrimSpace(cfg.CodexExePath),
		codexExeFinder:       cfg.CodexExeFinder,
		codexCandidateFinder: candFinder,
		msixStager:           msixStager,
		diagLogPath:          strings.TrimSpace(cfg.DiagLogPath),
		clientFactory:        clientFactory,
		attemptTimeout:       timeout,
		saveRetryTTL:         retryTTL,
		gate:                 gate,
		attempts:             make(map[string]*OAuthAttempt),
	}, nil
}

func generateAttemptID() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func (m *oauthManager) BeginLogin(ctx context.Context, mode, expectedEmail, expectedAccountID string) (*OAuthAttempt, error) {
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if normMode == "" {
		normMode = "add"
	}
	if normMode != "add" && normMode != "reauth" {
		return nil, errors.New("invalid login mode")
	}
	normEmail := strings.ToLower(strings.TrimSpace(expectedEmail))

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errors.New("OAuth manager closed")
	}
	if m.activeAttempt != nil {
		m.mu.Unlock()
		return nil, model.ErrOperationInProgress
	}

	var expectedRev uint64
	if normMode == "reauth" && normEmail != "" {
		if acc, err := m.store.GetAccount(normEmail); err == nil && acc != nil {
			expectedRev = acc.Revision
			if expectedAccountID == "" {
				if _, accID, valErr := model.ValidateAuth(acc.AuthData); valErr == nil {
					expectedAccountID = accID
				}
			}
		}
	}

	attemptID := generateAttemptID()
	candHome := filepath.Join(m.runtimeBaseDir, attemptID)
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, m.attemptTimeout)

	attempt := &OAuthAttempt{
		workerDone:        make(chan struct{}),
		AttemptID:         attemptID,
		Mode:              normMode,
		ExpectedEmail:     normEmail,
		ExpectedAccountID: strings.TrimSpace(expectedAccountID),
		ExpectedRevision:  expectedRev,
		CandidateHome:     candHome,
		CandidateAuthPath: filepath.Join(candHome, "auth.json"),
		StartTime:         time.Now().UTC(),
		DoneChan:          make(chan LoginResult, 1),
		CancelFn:          cancel,
		stage:             "preparing",
		subscribers:       make(map[chan AttemptSnapshot]struct{}),
	}

	m.activeAttempt = attempt
	m.attempts[attemptID] = attempt
	m.workers.Add(1)
	m.mu.Unlock()

	attempt.publish(LoginResult{AttemptID: attemptID, Stage: "preparing"}, "")

	go func() {
		defer m.workers.Done()
		defer close(attempt.workerDone)
		m.run(runCtx, attempt)
	}()

	return attempt, nil
}

func (m *oauthManager) cleanCandidateHomeContents(candHome string) error {
	rel, err := filepath.Rel(m.runtimeBaseDir, candHome)
	if err != nil || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") || filepath.Dir(candHome) != m.runtimeBaseDir {
		return errors.New("candidate cleanup containment failed")
	}
	if err := credentialio.CheckPath(candHome); err != nil {
		return err
	}
	entries, err := os.ReadDir(candHome)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return credentialio.PrivateDir(candHome)
		}
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, e := range entries {
		p := filepath.Join(candHome, e.Name())
		if e.IsDir() {
			if err := credentialio.RemoveAll(ctx, p); err != nil {
				return err
			}
		} else {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (m *oauthManager) run(ctx context.Context, attempt *OAuthAttempt) {
	if err := credentialio.PrivateDir(attempt.CandidateHome); err != nil {
		appendOAuthDiagLog(m.diagLogPath, oauthDiagEntry{
			AttemptID: attempt.AttemptID,
			Mode:      attempt.Mode,
			Stage:     "preparing",
			Code:      "OAUTH_CANDIDATE_DIR_FAILED",
			Detail:    err.Error(),
		})
		m.failWithCode(attempt, "preparing", "OAUTH_CANDIDATE_DIR_FAILED", fmt.Errorf("cannot create private candidate: %w", err), false)
		return
	}

	var candidates []connector.CodexBinaryCandidate
	if m.codexExePath != "" {
		candidates = append(candidates, connector.CodexBinaryCandidate{Path: m.codexExePath, Source: "config_override"})
	} else if m.codexExeFinder != nil {
		if p, err := m.codexExeFinder(); err == nil && strings.TrimSpace(p) != "" {
			candidates = append(candidates, connector.CodexBinaryCandidate{Path: p, Source: "custom_finder"})
		}
	}
	if len(candidates) == 0 && m.codexCandidateFinder != nil {
		candidates = m.codexCandidateFinder()
	}

	var probes []candidateProbeRecord
	tryCandidate := func(cand connector.CodexBinaryCandidate) (connector.OAuthClient, string, error) {
		if attempt.IsCanceled() || ctx.Err() != nil {
			return nil, "OAUTH_TIMEOUT", ctx.Err()
		}
		_ = m.cleanCandidateHomeContents(attempt.CandidateHome)
		client, err := m.clientFactory(connector.OAuthClientConfig{
			CodexExePath:  cand.Path,
			CandidateHome: attempt.CandidateHome,
			RPCTimeout:    20 * time.Second,
		})
		if err != nil {
			probes = append(probes, candidateProbeRecord{
				Source: cand.Source,
				Path:   cand.Path,
				Stage:  "start",
				Result: "start_failed",
				Stderr: truncateDiagDetail(err.Error()),
			})
			return nil, "CODEX_RUNTIME_START_FAILED", fmt.Errorf("cannot start isolated Codex runtime: %w", err)
		}
		if err := client.Initialize(ctx); err != nil {
			stderr := extractClientStderr(client)
			_ = client.Close()
			probes = append(probes, candidateProbeRecord{
				Source: cand.Source,
				Path:   cand.Path,
				Stage:  "initialize",
				Result: "handshake_failed",
				Stderr: stderr,
			})
			return nil, "CODEX_HANDSHAKE_FAILED", fmt.Errorf("Codex handshake failed: %w", err)
		}
		probes = append(probes, candidateProbeRecord{
			Source: cand.Source,
			Path:   cand.Path,
			Stage:  "initialize",
			Result: "ok",
		})
		return client, "", nil
	}

	var client connector.OAuthClient
	var lastCode string
	var lastErr error
	for _, cand := range candidates {
		c, code, err := tryCandidate(cand)
		if err == nil {
			client = c
			break
		}
		lastCode = code
		lastErr = err
	}

	msixAttempted := false
	msixResult := ""
	if client == nil && m.msixStager != nil && !attempt.IsCanceled() && ctx.Err() == nil {
		msixAttempted = true
		stagedCand, err := m.msixStager(ctx)
		if err != nil {
			msixResult = "stage_failed"
			if lastCode == "" {
				lastCode = "CODEX_MSIX_STAGE_FAILED"
				lastErr = err
			}
		} else {
			msixResult = "staged"
			c, code, err := tryCandidate(stagedCand)
			if err == nil {
				client = c
			} else {
				lastCode = code
				lastErr = err
			}
		}
	}

	if client == nil {
		if lastCode == "" {
			lastCode = "CODEX_BINARY_NOT_FOUND"
			lastErr = connector.ErrCodexBinaryNotFound
		}
		appendOAuthDiagLog(m.diagLogPath, oauthDiagEntry{
			AttemptID:       attempt.AttemptID,
			Mode:            attempt.Mode,
			Stage:           "preparing",
			Code:            lastCode,
			CandidatesTried: probes,
			MSIXAttempted:   msixAttempted,
			MSIXResult:      msixResult,
			Detail:          summarizeCandidateProbes(probes, msixAttempted, msixResult),
		})
		m.failWithCode(attempt, "preparing", lastCode, lastErr, false)
		return
	}

	attempt.mu.Lock()
	attempt.client = client
	attempt.mu.Unlock()

	startRes, err := client.StartLogin(ctx)
	if err != nil {
		appendOAuthDiagLog(m.diagLogPath, oauthDiagEntry{
			AttemptID: attempt.AttemptID,
			Mode:      attempt.Mode,
			Stage:     "login",
			Code:      "CODEX_LOGIN_START_FAILED",
			Detail:    extractClientStderr(client),
		})
		m.failWithCode(attempt, "login", "CODEX_LOGIN_START_FAILED", fmt.Errorf("Codex could not start OAuth: %w", err), false)
		return
	}

	attempt.mu.Lock()
	attempt.LoginID = startRes.LoginID
	attempt.AuthURL = startRes.AuthURL
	attempt.mu.Unlock()
	attempt.publish(LoginResult{AttemptID: attempt.AttemptID, Stage: "waiting_browser"}, startRes.AuthURL)

	completed, err := client.WaitForLoginCompleted(ctx, startRes.LoginID)
	if err != nil {
		if attempt.IsCanceled() {
			return
		}
		code := "OAUTH_FAILED"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "OAUTH_TIMEOUT"
		}
		m.failWithCode(attempt, "waiting_browser", code, err, false)
		return
	}
	if completed == nil || !completed.Success {
		errMsg := "OAuth provider did not complete authentication"
		if completed != nil && completed.Error != nil && strings.TrimSpace(*completed.Error) != "" {
			errMsg = strings.TrimSpace(*completed.Error)
		}
		m.failWithCode(attempt, "waiting_browser", "OAUTH_FAILED", errors.New(errMsg), false)
		return
	}

	attempt.publish(LoginResult{AttemptID: attempt.AttemptID, Stage: "verifying"}, "")

	email, planType, err := client.ReadAccount(ctx)
	if err != nil {
		m.failWithCode(attempt, "verifying", "OAUTH_FAILED", err, false)
		return
	}

	rawAuth, err := credentialio.Read(attempt.CandidateAuthPath)
	if err != nil {
		m.failWithCode(attempt, "verifying", "OAUTH_FAILED", fmt.Errorf("candidate credential file unreadable: %w", err), false)
		return
	}
	authEmail, authAccID, err := model.ValidateAuth(rawAuth)
	if err != nil {
		m.failWithCode(attempt, "verifying", "OAUTH_FAILED", err, false)
		return
	}
	if email != "" && !strings.EqualFold(email, authEmail) {
		m.failWithCode(attempt, "verifying", "OAUTH_IDENTITY_MISMATCH", errors.New("verified account email or token claim mismatch"), false)
		return
	}
	if attempt.ExpectedEmail != "" && !strings.EqualFold(attempt.ExpectedEmail, authEmail) {
		m.failWithCode(attempt, "verifying", "OAUTH_IDENTITY_MISMATCH", errors.New("verified account email or token claim mismatch"), false)
		return
	}
	if attempt.ExpectedAccountID != "" && attempt.ExpectedAccountID != authAccID {
		m.failWithCode(attempt, "verifying", "OAUTH_IDENTITY_MISMATCH", errors.New("verified account email or token claim mismatch"), false)
		return
	}

	attempt.mu.Lock()
	attempt.rawAuthData = rawAuth
	attempt.planType = planType
	attempt.resolvedMail = strings.ToLower(strings.TrimSpace(authEmail))
	attempt.resolvedID = authAccID
	attempt.mu.Unlock()

	if err := m.save(ctx, attempt); err != nil {
		m.failWithCode(attempt, "saving", "OAUTH_FAILED", err, true)
	}
}

func (m *oauthManager) save(_ context.Context, attempt *OAuthAttempt) error {
	attempt.mu.Lock()
	raw := attempt.rawAuthData
	email := attempt.resolvedMail
	accID := attempt.resolvedID
	plan := attempt.planType
	rev := attempt.ExpectedRevision
	attempt.stage = "saving"
	attempt.mu.Unlock()

	env := &model.CodexAccountEnvelope{
		Email:      email,
		Status:     "on",
		PlanType:   plan,
		AuthData:   json.RawMessage(raw),
		Revision:   rev,
		Generation: model.CredentialGeneration(raw),
	}
	if err := m.store.SaveAccount(email, env); err != nil {
		return err
	}

	attempt.mu.Lock()
	attempt.committed = true
	attempt.failed = false
	if attempt.retryTimer != nil {
		attempt.retryTimer.Stop()
		attempt.retryTimer = nil
	}
	attempt.mu.Unlock()

	res := LoginResult{
		AttemptID: attempt.AttemptID,
		Email:     email,
		AccountID: accID,
		Stage:     "success",
	}
	attempt.publish(res, "")
	select {
	case attempt.DoneChan <- res:
	default:
	}
	m.finishCleanup(attempt)
	return nil
}

func (m *oauthManager) failWithCode(attempt *OAuthAttempt, stage, code string, err error, retryable bool) {
	attempt.mu.Lock()
	if attempt.canceled || attempt.committed {
		attempt.mu.Unlock()
		return
	}
	attempt.failed = true
	attempt.lastError = err
	if retryable {
		attempt.saveFailedAt = time.Now()
		attempt.stage = "save_failed"
		if attempt.retryTimer != nil {
			attempt.retryTimer.Stop()
		}
		attempt.retryTimer = time.AfterFunc(m.saveRetryTTL, func() {
			m.expire(attempt)
		})
	}
	attempt.mu.Unlock()

	res := LoginResult{
		AttemptID: attempt.AttemptID,
		Email:     attempt.resolvedMail,
		AccountID: attempt.resolvedID,
		Stage:     stage,
		Err:       err,
		ErrorCode: code,
		Retryable: retryable,
	}
	attempt.publish(res, "")
	if !retryable {
		select {
		case attempt.DoneChan <- res:
		default:
		}
		m.finishCleanup(attempt)
	}
}

func (m *oauthManager) expire(attempt *OAuthAttempt) {
	attempt.mu.Lock()
	if attempt.committed || attempt.canceled {
		attempt.mu.Unlock()
		return
	}
	attempt.failed = true
	attempt.stage = "expired"
	attempt.mu.Unlock()

	res := LoginResult{
		AttemptID: attempt.AttemptID,
		Stage:     "expired",
		Err:       errors.New("OAuth login timed out"),
		ErrorCode: "OAUTH_TIMEOUT",
	}
	attempt.publish(res, "")
	select {
	case attempt.DoneChan <- res:
	default:
	}
	m.finishCleanup(attempt)
}

func (m *oauthManager) cleanup(attempt *OAuthAttempt) error {
	attempt.cleanupMu.Lock()
	defer attempt.cleanupMu.Unlock()

	attempt.mu.Lock()
	client := attempt.client
	attempt.client = nil
	attempt.mu.Unlock()

	if client != nil {
		_ = client.Close()
	}

	if attempt.CandidateHome == "" {
		return nil
	}
	rel, err := filepath.Rel(m.runtimeBaseDir, attempt.CandidateHome)
	if err != nil || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") || filepath.Dir(attempt.CandidateHome) != m.runtimeBaseDir {
		return errors.New("candidate cleanup containment failed")
	}
	if err := credentialio.CheckPath(attempt.CandidateHome); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return credentialio.RemoveAll(ctx, attempt.CandidateHome)
}

func (m *oauthManager) finishCleanup(attempt *OAuthAttempt) {
	if err := m.cleanup(attempt); err != nil {
		appendOAuthDiagLog(m.diagLogPath, oauthDiagEntry{
			AttemptID: attempt.AttemptID,
			Mode:      attempt.Mode,
			Stage:     "cleanup",
			Code:      "OAUTH_CLEANUP_FAILED",
			Detail:    truncateDiagDetail(err.Error()),
		})
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeAttempt == attempt {
		m.activeAttempt = nil
	}
}

func (m *oauthManager) CancelActiveLogin() error {
	m.mu.Lock()
	attempt := m.activeAttempt
	m.mu.Unlock()

	if attempt == nil {
		return nil
	}
	attempt.mu.Lock()
	if attempt.committed {
		attempt.mu.Unlock()
		return nil
	}
	attempt.canceled = true
	if attempt.retryTimer != nil {
		attempt.retryTimer.Stop()
		attempt.retryTimer = nil
	}
	cancelFn := attempt.CancelFn
	client := attempt.client
	loginID := attempt.LoginID
	attempt.mu.Unlock()

	if client != nil && loginID != "" {
		cCtx, cCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = client.CancelLogin(cCtx, loginID)
		cCancel()
	}
	if cancelFn != nil {
		cancelFn()
	}

	res := LoginResult{
		AttemptID: attempt.AttemptID,
		Stage:     "canceled",
		Err:       errors.New("OAuth login canceled"),
	}
	attempt.publish(res, "")
	select {
	case attempt.DoneChan <- res:
	default:
	}

	timer := time.NewTimer(3 * time.Second)
	select {
	case <-attempt.workerDone:
		timer.Stop()
	case <-timer.C:
	}
	m.finishCleanup(attempt)
	return nil
}

func (m *oauthManager) IsAttemptActive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeAttempt != nil
}

func (m *oauthManager) GetActiveAttempt() *OAuthAttempt {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeAttempt
}

func (m *oauthManager) RetrySave(ctx context.Context, attemptID string) error {
	m.mu.Lock()
	attempt := m.attempts[attemptID]
	m.mu.Unlock()
	if attempt == nil {
		return errors.New("no active OAuth attempt")
	}
	if attempt.IsCommitted() {
		return nil
	}
	if err := m.save(ctx, attempt); err != nil {
		m.failWithCode(attempt, "saving", "OAUTH_FAILED", err, true)
		return err
	}
	return nil
}

func (m *oauthManager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	active := m.activeAttempt
	m.mu.Unlock()

	if active != nil {
		_ = m.CancelActiveLogin()
	}
	m.workers.Wait()
	if active != nil {
		m.finishCleanup(active)
	}
	return nil
}
