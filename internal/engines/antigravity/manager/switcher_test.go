package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"switchacc/internal/engines/antigravity/clireloader"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/platform/proc"
)

func startMockLSServer(t *testing.T, emailFn func() string) (*httptest.Server, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/GetAuthStatus"):
			_ = json.NewEncoder(w).Encode(map[string]any{"hasValidAuth": true})
		case strings.HasSuffix(r.URL.Path, "/GetUserStatus"):
			_ = json.NewEncoder(w).Encode(map[string]any{"email": emailFn()})
		case strings.HasSuffix(r.URL.Path, "/AuthLogout"):
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	t.Cleanup(srv.Close)
	_, portStr, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("parse mock server addr: %v", err)
	}
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}
	return srv, port
}

func newTestManager(t *testing.T) (*AccountManager, string) {
	t.Helper()
	dir := t.TempDir()
	mgr, err := NewAccountManager(filepath.Join(dir, "accounts"))
	if err != nil {
		t.Fatalf("NewAccountManager: %v", err)
	}
	storagePath := filepath.Join(dir, "storage.json")
	if err := os.WriteFile(storagePath, []byte(`{}`), 0o600); err != nil {
		t.Fatalf("write storage.json: %v", err)
	}
	mgr.reloader.StoragePath = storagePath
	mgr.reloader.Sleeper = func(ctx context.Context, d time.Duration) error { return ctx.Err() }
	mgr.wincredWriter = func(tok *model.TokenData) error { return nil }
	mgr.wincredVerifier = func(tok *model.TokenData) error { return nil }
	mgr.wincredCandidatesReader = nil
	mgr.wincredReader = func() (*model.TokenData, error) { return nil, errors.New("not found") }
	mgr.cliReloader = &clireloader.Reloader{
		ProcessLister: func() ([]proc.ProcessInfo, error) { return nil, nil },
		Sleeper:       func(ctx context.Context, d time.Duration) error { return ctx.Err() },
	}
	return mgr, storagePath
}

func TestSwitchAccountA2HotSyncSucceedsWithoutKill(t *testing.T) {
	mgr, storagePath := newTestManager(t)
	gcpTrue := true
	tok := &model.TokenData{
		AccessToken:  "target-access",
		RefreshToken: "target-refresh",
		Email:        "target@example.com",
		Expiry:       time.Now().Add(2 * time.Hour),
		IsGcpTos:     &gcpTrue,
	}
	if err := mgr.store.SaveAccount("target@example.com", tok); err != nil {
		t.Fatalf("SaveAccount: %v", err)
	}

	_, port := startMockLSServer(t, func() string { return "target@example.com" })
	var killCalled atomic.Bool
	var focused atomic.Bool

	mgr.desktopRunningFn = func(ctx context.Context) bool { return true }
	mgr.reloader.ServerDiscoverer = func() (*connector.ServerInfo, error) {
		return &connector.ServerInfo{PID: 5001, Port: port}, nil
	}
	mgr.reloader.ProcessKiller = func(ctx context.Context) error {
		killCalled.Store(true)
		return nil
	}
	mgr.reloader.WindowFocuser = func() error {
		focused.Store(true)
		return nil
	}

	// Wire desktop + CLI continuation mocks
	mgr.continuation.CaptureFunc = func(req continuation.CaptureRequest) (string, []continuation.ActiveThread, error) {
		return "", []continuation.ActiveThread{{ThreadID: "desk-1"}}, nil
	}
	mgr.continuation.DispatchFunc = func(ctx context.Context, client *connector.Client, threads []continuation.ActiveThread, prompt string) (*continuation.ContinuationSummary, error) {
		return &continuation.ContinuationSummary{TotalThreads: 1, SuccessCount: 1, SuccessThreads: []string{"desk-1"}}, nil
	}
	var stopped, resumed atomic.Bool
	mgr.cliReloader.CLIDataDir = t.TempDir()
	mgr.cliReloader.ProcessLister = func() ([]proc.ProcessInfo, error) {
		if stopped.Load() {
			return nil, nil
		}
		return []proc.ProcessInfo{{PID: 12345, ExeName: "agy.exe", CommandLine: "agy.exe --conversation cli-1"}}, nil
	}
	mgr.cliReloader.ProcessKiller = func(context.Context, int, time.Duration) error { stopped.Store(true); return nil }
	mgr.cliReloader.WorkingDirReader = func(int) string { return "" }
	mgr.cliReloader.BinaryResolver = func() string { return "agy.exe" }
	mgr.cliReloader.TerminalLauncher = func(_ context.Context, s clireloader.LaunchSpec) error {
		if !strings.Contains(strings.Join(s.Args, " "), "--conversation cli-1 -i ") || resumed.Swap(true) {
			t.Errorf("unexpected CLI resume: %v", s.Args)
		}
		return nil
	}
	cliPath := filepath.Join(t.TempDir(), "cli.json")
	mgr.cliContinuation.CaptureFunc = func(req continuation.CaptureRequest) (string, []continuation.ActiveThread, error) {
		if err := os.WriteFile(cliPath, []byte(`{"active_threads":[{"thread_id":"cli-1"}]}`), 0600); err != nil {
			t.Fatal(err)
		}
		return cliPath, []continuation.ActiveThread{{ThreadID: "stale-in-memory"}}, nil
	}
	mgr.cliContinuation.DispatchFunc = func(ctx context.Context, client *connector.Client, threads []continuation.ActiveThread, prompt string) (*continuation.ContinuationSummary, error) {
		t.Fatal("CLI work dispatched to desktop")
		return nil, nil
	}

	res, err := mgr.SwitchAccountWithOptions(context.Background(), "target@example.com", SwitchOptions{
		TimelineDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("SwitchAccountWithOptions failed: %v", err)
	}
	if !res.Success || !res.HotSwapped {
		t.Fatalf("expected Success=true HotSwapped=true, got %+v", res)
	}
	if killCalled.Load() {
		t.Fatalf("A2 hot-sync succeeded; A1 ProcessKiller should NOT have been called")
	}
	if !focused.Load() {
		t.Fatalf("expected EnsureForeground to be called after dispatch")
	}
	if res.ContinuationSummary == nil || res.ContinuationSummary.SuccessCount != 2 {
		t.Fatalf("expected merged desktop+CLI continuation summary with SuccessCount=2, got %+v", res.ContinuationSummary)
	}
	if !resumed.Load() {
		t.Fatal("CLI snapshot was not resumed")
	}
	if mgr.cliContinuation.LastSwitchAt().IsZero() {
		t.Fatalf("expected cliContinuation.RecordSwitchCompleted to be called")
	}

	email, isGcp, hasGcp := reloader.ReadAppStorageLastLoginInfo(storagePath)
	if email != "target@example.com" || !isGcp || !hasGcp {
		t.Fatalf("expected app storage synced with gcp=true, got (%q, %v, %v)", email, isGcp, hasGcp)
	}
}

func TestSwitchAccountA2MismatchFallsBackToA1AndVerifiesRAM(t *testing.T) {
	mgr, _ := newTestManager(t)
	tok := &model.TokenData{
		AccessToken:  "target-access",
		RefreshToken: "target-refresh",
		Email:        "target@example.com",
		Expiry:       time.Now().Add(2 * time.Hour),
	}
	if err := mgr.store.SaveAccount("target@example.com", tok); err != nil {
		t.Fatalf("SaveAccount: %v", err)
	}

	var recycled atomic.Bool
	_, port := startMockLSServer(t, func() string {
		if !recycled.Load() {
			return "old@example.com"
		}
		return "target@example.com"
	})

	mgr.desktopRunningFn = func(ctx context.Context) bool { return true }
	mgr.reloader.ProcessLister = func() []proc.ProcessStamp { return []proc.ProcessStamp{{PID: 6001}} }
	mgr.reloader.PIDAliveChecker = func(st proc.ProcessStamp) bool { return !recycled.Load() }
	mgr.reloader.ProcessKiller = func(ctx context.Context) error {
		recycled.Store(true)
		return nil
	}
	mgr.reloader.ServerDiscoverer = func() (*connector.ServerInfo, error) {
		if !recycled.Load() {
			return &connector.ServerInfo{PID: 6001, Port: port}, nil
		}
		return &connector.ServerInfo{PID: 6002, Port: port}, nil
	}
	mgr.reloader.AuthStatusSyncer = func(ctx context.Context, client *connector.Client, targetEmail string) (*connector.UserStatus, error) {
		return client.GetUserStatus(ctx)
	}
	mgr.reloader.WindowFocuser = func() error { return nil }

	res, err := mgr.SwitchAccountWithOptions(context.Background(), "target@example.com", SwitchOptions{
		SkipContinuation: true,
		TimelineDir:      t.TempDir(),
	})
	if err != nil {
		t.Fatalf("SwitchAccountWithOptions failed: %v", err)
	}
	if !recycled.Load() {
		t.Fatalf("expected fallback to A1 RecycleLanguageServer when A2 RAM email mismatched")
	}
	if !res.Success || !res.HotSwapped {
		t.Fatalf("expected Success=true HotSwapped=true, got %+v", res)
	}
}

func TestSwitchAccountA1RAMMismatchFailsAndRelaunchesCLI(t *testing.T) {
	mgr, _ := newTestManager(t)
	tok := &model.TokenData{
		AccessToken:  "target-access",
		RefreshToken: "target-refresh",
		Email:        "target@example.com",
		Expiry:       time.Now().Add(2 * time.Hour),
	}
	if err := mgr.store.SaveAccount("target@example.com", tok); err != nil {
		t.Fatalf("SaveAccount: %v", err)
	}

	_, port := startMockLSServer(t, func() string { return "wrong@example.com" })

	var cliStopped atomic.Bool
	var cliRelaunched atomic.Bool
	mgr.cliReloader = &clireloader.Reloader{
		ProcessLister: func() ([]proc.ProcessInfo, error) {
			if cliStopped.Load() {
				return nil, nil
			}
			return []proc.ProcessInfo{{PID: 7777, ExeName: "agy.exe", ExePath: `C:\bin\agy.exe`}}, nil
		},
		ProcessKiller: func(ctx context.Context, pid int, timeout time.Duration) error {
			cliStopped.Store(true)
			return nil
		},
		WorkingDirReader: func(pid int) string { return `C:\work` },
		TerminalLauncher: func(ctx context.Context, spec clireloader.LaunchSpec) error {
			cliRelaunched.Store(true)
			return nil
		},
		BinaryResolver: func() string { return "agy.exe" },
		Sleeper:        func(ctx context.Context, d time.Duration) error { return ctx.Err() },
	}

	var recycled atomic.Bool
	mgr.desktopRunningFn = func(ctx context.Context) bool { return true }
	mgr.reloader.ProcessLister = func() []proc.ProcessStamp { return []proc.ProcessStamp{{PID: 7001}} }
	mgr.reloader.PIDAliveChecker = func(st proc.ProcessStamp) bool { return !recycled.Load() }
	mgr.reloader.ProcessKiller = func(ctx context.Context) error {
		recycled.Store(true)
		return nil
	}
	mgr.reloader.ServerDiscoverer = func() (*connector.ServerInfo, error) {
		if !recycled.Load() {
			return &connector.ServerInfo{PID: 7001, Port: port}, nil
		}
		return &connector.ServerInfo{PID: 7002, Port: port}, nil
	}
	mgr.reloader.AuthStatusSyncer = func(ctx context.Context, client *connector.Client, targetEmail string) (*connector.UserStatus, error) {
		return client.GetUserStatus(ctx)
	}

	_, err := mgr.SwitchAccountWithOptions(context.Background(), "target@example.com", SwitchOptions{
		SkipContinuation: true,
		TimelineDir:      t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "identity mismatch in RAM: expected target@example.com, got wrong@example.com") {
		t.Fatalf("expected RAM identity mismatch error, got: %v", err)
	}
	if !cliRelaunched.Load() {
		t.Fatalf("expected stopped CLI instances to be relaunched on A1 RAM mismatch")
	}
}

func TestSwitchAccountConsistencyFailureAbortsAndRelaunchesCLI(t *testing.T) {
	mgr, _ := newTestManager(t)
	tok := &model.TokenData{
		AccessToken:  "target-access",
		RefreshToken: "target-refresh",
		Email:        "target@example.com",
		Expiry:       time.Now().Add(2 * time.Hour),
	}
	if err := mgr.store.SaveAccount("target@example.com", tok); err != nil {
		t.Fatalf("SaveAccount: %v", err)
	}

	var cliStopped atomic.Bool
	var cliRelaunched atomic.Bool
	mgr.cliReloader = &clireloader.Reloader{
		ProcessLister: func() ([]proc.ProcessInfo, error) {
			if cliStopped.Load() {
				return nil, nil
			}
			return []proc.ProcessInfo{{PID: 8888, ExeName: "agy.exe", ExePath: `C:\bin\agy.exe`}}, nil
		},
		ProcessKiller: func(ctx context.Context, pid int, timeout time.Duration) error {
			cliStopped.Store(true)
			return nil
		},
		WorkingDirReader: func(pid int) string { return `C:\work` },
		TerminalLauncher: func(ctx context.Context, spec clireloader.LaunchSpec) error {
			cliRelaunched.Store(true)
			return nil
		},
		BinaryResolver: func() string { return "agy.exe" },
		Sleeper:        func(ctx context.Context, d time.Duration) error { return ctx.Err() },
	}
	mgr.desktopRunningFn = func(ctx context.Context) bool { return false }
	mgr.wincredVerifier = func(tok *model.TokenData) error {
		return errors.New("opposite legacy slot still present")
	}

	_, err := mgr.SwitchAccountWithOptions(context.Background(), "target@example.com", SwitchOptions{
		SkipContinuation: true,
		TimelineDir:      t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "opposite legacy slot still present") {
		t.Fatalf("expected consistency failure error, got: %v", err)
	}
	if !cliRelaunched.Load() {
		t.Fatalf("expected stopped CLI instances to be relaunched when consistency check fails")
	}
}

type unavailableOAuth struct{ called bool }

func (r *unavailableOAuth) RefreshToken(context.Context, string) (*connector.TokenRefreshResult, error) {
	r.called = true
	return nil, errors.New("temporary refresh failure")
}

func TestSwitchStoredGrantAfterRefreshError(t *testing.T) {
	m, storagePath := newTestManager(t)
	const email = "next@example.com"
	old := &model.TokenData{Email: email, AccessToken: "expired", RefreshToken: "saved", Expiry: time.Now().Add(-time.Hour), Unified: true}
	if err := m.store.SaveAccount(email, old); err != nil {
		t.Fatal(err)
	}
	refresh := &unavailableOAuth{}
	m.oauthRefresher = refresh
	m.desktopRunningFn = func(context.Context) bool { return false }
	m.wincredWriter = func(tok *model.TokenData) error {
		name, _, _ := reloader.ReadAppStorageLastLoginInfo(storagePath)
		if name != email || !refresh.called || !tok.SameSession(old) {
			t.Fatal("storage must be synchronized before writing the original grant")
		}
		return nil
	}
	res, err := m.SwitchAccountWithOptions(context.Background(), email, SwitchOptions{TimelineDir: t.TempDir(), SkipContinuation: true})
	if err != nil || !res.CredentialSwitched {
		t.Fatalf("stored credential handoff failed: %v", err)
	}
	got, err := m.store.GetAccount(email)
	if err != nil || !got.SameSession(old) {
		t.Fatal("failed refresh modified saved grant")
	}
}

func TestLogoutBeforeCaptureAndOnlyWithValidTarget(t *testing.T) {
	m, _ := newTestManager(t)
	const email = "next@example.com"
	var loggedOut atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/AuthLogout") {
			loggedOut.Store(true)
		}
		fmt.Fprint(w, `{"email":"next@example.com","hasValidAuth":true}`)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	m.desktopRunningFn = func(context.Context) bool { return true }
	m.reloader.ServerDiscoverer = func() (*connector.ServerInfo, error) { return &connector.ServerInfo{PID: 1234, Port: port}, nil }
	m.reloader.WindowFocuser = func() error { return nil }
	opts := SwitchOptions{TimelineDir: t.TempDir()}
	if _, err := m.SwitchAccountWithOptions(context.Background(), email, opts); err == nil || loggedOut.Load() {
		t.Fatal("logout with missing target")
	}
	if err := m.store.SaveAccount(email, &model.TokenData{Email: email, AccessToken: "valid", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	captured := false
	m.continuation.CaptureFunc = func(continuation.CaptureRequest) (string, []continuation.ActiveThread, error) {
		captured = true
		if !loggedOut.Load() {
			t.Fatal("capture before logout")
		}
		return "", nil, nil
	}
	if _, err := m.SwitchAccountWithOptions(context.Background(), email, opts); err != nil || !captured {
		t.Fatalf("switch failed: %v", err)
	}
}
