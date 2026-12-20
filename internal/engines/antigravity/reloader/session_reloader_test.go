package reloader

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/platform/proc"
)

func TestSyncAppStorageToSWithGcpAndRead(t *testing.T) {
	dir := t.TempDir()
	storagePath := filepath.Join(dir, "storage.json")
	if err := os.WriteFile(storagePath, []byte(`{"existing":"keep"}`), 0o600); err != nil {
		t.Fatalf("write initial storage: %v", err)
	}

	if err := SyncAppStorageToSWithGcp(storagePath, "  User@Example.COM ", true); err != nil {
		t.Fatalf("SyncAppStorageToSWithGcp(true) failed: %v", err)
	}

	raw, err := os.ReadFile(storagePath)
	if err != nil {
		t.Fatalf("read storage: %v", err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("unmarshal storage: %v", err)
	}
	if root["existing"] != "keep" {
		t.Fatalf("existing key lost: %v", root["existing"])
	}
	if root["jetski.onboarding.lastLoginUsername"] != "user@example.com" {
		t.Fatalf("unexpected username: %v", root["jetski.onboarding.lastLoginUsername"])
	}
	if root["jetski.onboarding.lastLoginIsGcpTos"] != "true" {
		t.Fatalf("unexpected isGcpTos: %v", root["jetski.onboarding.lastLoginIsGcpTos"])
	}

	email, isGcp, hasGcp := ReadAppStorageLastLoginInfo(storagePath)
	if email != "user@example.com" || !isGcp || !hasGcp {
		t.Fatalf("ReadAppStorageLastLoginInfo got (%q, %v, %v), want (user@example.com, true, true)", email, isGcp, hasGcp)
	}
	if got := ReadAppStorageLastLogin(storagePath); got != "user@example.com" {
		t.Fatalf("ReadAppStorageLastLogin got %q, want user@example.com", got)
	}

	// Verify false flag
	if err := SyncAppStorageToSWithGcp(storagePath, "other@example.com", false); err != nil {
		t.Fatalf("SyncAppStorageToSWithGcp(false) failed: %v", err)
	}
	email, isGcp, hasGcp = ReadAppStorageLastLoginInfo(storagePath)
	if email != "other@example.com" || isGcp || !hasGcp {
		t.Fatalf("ReadAppStorageLastLoginInfo got (%q, %v, %v), want (other@example.com, false, true)", email, isGcp, hasGcp)
	}

	// Verify legacy key fallback only when jetski.onboarding.lastLoginUsername is absent
	legacyPath := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyPath, []byte(`{"lastLoginEmail":"Legacy@Example.com"}`), 0o600); err != nil {
		t.Fatalf("write legacy storage: %v", err)
	}
	email, isGcp, hasGcp = ReadAppStorageLastLoginInfo(legacyPath)
	if email != "legacy@example.com" || isGcp || hasGcp {
		t.Fatalf("legacy fallback got (%q, %v, %v), want (legacy@example.com, false, false)", email, isGcp, hasGcp)
	}
}

func TestIsExcludedAntigravityProcess(t *testing.T) {
	selfPID := os.Getpid()
	cases := []struct {
		name    string
		info    proc.ProcessInfo
		wantExc bool
	}{
		{"self pid", proc.ProcessInfo{PID: selfPID, ExeName: "Antigravity.exe"}, true},
		{"cli exe", proc.ProcessInfo{PID: 99991, ExeName: "antigravity-cli.exe"}, true},
		{"the_companys", proc.ProcessInfo{PID: 99992, ExeName: "The_CompanyS.exe"}, true},
		{"the-company-s", proc.ProcessInfo{PID: 99993, ExeName: "the-company-s-antigravity.exe"}, true},
		{"switchacc", proc.ProcessInfo{PID: 99994, ExeName: "switchacc-antigravity.exe"}, true},
		{"auto_switcher", proc.ProcessInfo{PID: 99995, ExeName: "antigravity_auto_switcher.exe"}, true},
		{"auto-switcher", proc.ProcessInfo{PID: 99996, ExeName: "antigravity-auto-switcher.exe"}, true},
		{"language_server", proc.ProcessInfo{PID: 99997, ExeName: "language_server_windows_x64.exe"}, true},
		{"real desktop", proc.ProcessInfo{PID: 99998, ExeName: "Antigravity.exe", ExePath: `C:\Users\User\AppData\Local\Programs\Antigravity\Antigravity.exe`}, false},
	}

	for _, tc := range cases {
		if got := isExcludedAntigravityProcess(tc.info, selfPID); got != tc.wantExc {
			t.Errorf("%s: got excluded=%v, want %v", tc.name, got, tc.wantExc)
		}
	}
}

func TestRecycleLanguageServerRejectsOldPID(t *testing.T) {
	var killed atomic.Bool
	var discoverCalls atomic.Int32

	r := &SessionReloader{
		RestartBudget: NewRestartBudget(time.Minute, 5),
		Sleeper: func(ctx context.Context, d time.Duration) error {
			return ctx.Err()
		},
		ProcessLister: func() []proc.ProcessStamp {
			return []proc.ProcessStamp{{PID: 1001}}
		},
		PIDAliveChecker: func(st proc.ProcessStamp) bool {
			// Old PID 1001 appears alive during the first post-kill discovery attempt
			return st.PID == 1001 && discoverCalls.Load() < 3
		},
		ProcessKiller: func(ctx context.Context) error {
			killed.Store(true)
			return nil
		},
		ServerDiscoverer: func() (*connector.ServerInfo, error) {
			n := discoverCalls.Add(1)
			if n <= 2 {
				return &connector.ServerInfo{PID: 1001, Port: 18080}, nil
			}
			return &connector.ServerInfo{PID: 2002, Port: 18081}, nil
		},
		AuthStatusSyncer: func(ctx context.Context, client *connector.Client, targetEmail string) (*connector.UserStatus, error) {
			return &connector.UserStatus{Email: targetEmail}, nil
		},
	}

	info, us, err := r.RecycleLanguageServer(context.Background(), "new@example.com")
	if err != nil {
		t.Fatalf("RecycleLanguageServer failed: %v", err)
	}
	if !killed.Load() {
		t.Fatalf("expected ProcessKiller to be invoked")
	}
	if info == nil || info.PID != 2002 {
		t.Fatalf("expected fresh PID 2002, got %+v", info)
	}
	if us == nil || us.Email != "new@example.com" {
		t.Fatalf("unexpected user status: %+v", us)
	}
}

func TestSyncViaGetAuthStatusFailFastAndMismatchError(t *testing.T) {
	// 1. Fail-fast when HasValidAuth is false (GetAuthStatus called exactly once)
	var authCalls atomic.Int32
	srvInvalid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/GetAuthStatus") {
			authCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"hasValidAuth": false})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer srvInvalid.Close()
	_, portStr, _ := net.SplitHostPort(srvInvalid.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)

	r := &SessionReloader{Sleeper: func(ctx context.Context, d time.Duration) error { return nil }}
	if _, err := r.SyncViaGetAuthStatus(context.Background(), connector.NewClient(&connector.ServerInfo{PID: 1, Port: port}), "want@example.com"); err == nil {
		t.Fatalf("expected error when HasValidAuth is false")
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected GetAuthStatus called once (fail-fast), got %d", authCalls.Load())
	}

	// 2. Explicit non-nil error when RAM email mismatches expectedEmail
	srvMismatch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/GetAuthStatus"):
			_ = json.NewEncoder(w).Encode(map[string]any{"hasValidAuth": true})
		case strings.HasSuffix(r.URL.Path, "/GetUserStatus"):
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "wrong@example.com"})
		}
	}))
	defer srvMismatch.Close()
	_, portStr2, _ := net.SplitHostPort(srvMismatch.Listener.Addr().String())
	port2, _ := strconv.Atoi(portStr2)

	us, err := r.SyncViaGetAuthStatus(context.Background(), connector.NewClient(&connector.ServerInfo{PID: 1, Port: port2}), "want@example.com")
	if err == nil {
		t.Fatalf("expected non-nil error on RAM email mismatch, got status=%+v err=nil", us)
	}
}
