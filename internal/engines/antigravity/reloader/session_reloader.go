package reloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
	"switchacc/internal/platform/window"
)

// RestartBudget rate-limits language server kills within a rolling time window.
type RestartBudget struct {
	mu         sync.Mutex
	window     time.Duration
	maxKills   int
	timestamps []time.Time
	nowFn      func() time.Time
}

// NewRestartBudget creates a RestartBudget allowing maxKills within window.
func NewRestartBudget(window time.Duration, maxKills int) *RestartBudget {
	if window <= 0 {
		window = 60 * time.Second
	}
	if maxKills <= 0 {
		maxKills = 3
	}
	return &RestartBudget{
		window:   window,
		maxKills: maxKills,
		nowFn:    time.Now,
	}
}

func (b *RestartBudget) now() time.Time {
	if b != nil && b.nowFn != nil {
		return b.nowFn()
	}
	return time.Now()
}

// ReserveWithSleeper waits if the kill budget is exhausted, then reserves a kill slot.
func (b *RestartBudget) ReserveWithSleeper(ctx context.Context, sleepFn func(context.Context, time.Duration) error) error {
	if b == nil {
		return nil
	}
	if sleepFn == nil {
		sleepFn = defaultSleep
	}
	for {
		b.mu.Lock()
		now := b.now()
		cutoff := now.Add(-b.window)
		pruned := b.timestamps[:0]
		for _, ts := range b.timestamps {
			if ts.After(cutoff) {
				pruned = append(pruned, ts)
			}
		}
		b.timestamps = pruned
		if len(b.timestamps) < b.maxKills {
			b.timestamps = append(b.timestamps, now)
			b.mu.Unlock()
			return nil
		}
		waitDur := b.timestamps[0].Add(b.window).Sub(now)
		b.mu.Unlock()
		if waitDur <= 0 {
			waitDur = 100 * time.Millisecond
		}
		if err := sleepFn(ctx, waitDur); err != nil {
			return err
		}
	}
}

// SessionReloader manages Antigravity language server auth reload, restart, and app storage sync.
type SessionReloader struct {
	mu               sync.RWMutex
	PIDFinder        func() ([]int, error)
	WindowFinder     func() ([]window.Handle, error)
	ProcessKiller    func(context.Context) error
	ServerDiscoverer func() (*connector.ServerInfo, error)
	Sleeper          func(context.Context, time.Duration) error
	RestartBudget    *RestartBudget
	AuthStatusSyncer func(context.Context, *connector.Client, string) (*connector.UserStatus, error)
	WindowFocuser    func() error
	ProcessLister    func() []proc.ProcessStamp
	PIDAliveChecker  func(proc.ProcessStamp) bool
	StoragePath      string
}

// NewSessionReloader constructs a SessionReloader with default Windows platform hooks.
func NewSessionReloader() *SessionReloader {
	return &SessionReloader{
		PIDFinder:        FindAntigravityPIDs,
		WindowFinder:     FindAntigravityWindows,
		ProcessKiller:    DefaultKillLanguageServer,
		ServerDiscoverer: connector.DiscoverLanguageServer,
		Sleeper:          defaultSleep,
		RestartBudget:    NewRestartBudget(60*time.Second, 3),
		WindowFocuser:    EnsureAntigravityForeground,
		ProcessLister:    defaultListLanguageServerStamps,
		PIDAliveChecker:  proc.MatchesStamp,
		StoragePath:      GetDefaultAppStoragePath(),
	}
}

func defaultListLanguageServerStamps() []proc.ProcessStamp {
	cands, err := connector.QueryLanguageServerProcesses()
	if err != nil || len(cands) == 0 {
		return nil
	}
	stamps := make([]proc.ProcessStamp, 0, len(cands))
	for _, c := range cands {
		if c.PID <= 0 {
			continue
		}
		if st, ok := proc.GetProcessStamp(c.PID); ok {
			stamps = append(stamps, st)
		} else {
			stamps = append(stamps, proc.ProcessStamp{PID: c.PID})
		}
	}
	return stamps
}

func defaultOsTaskKill(ctx context.Context, name string) error {
	filter := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".exe")
	if filter != "" {
		if procs, err := proc.FindProcesses(filter); err == nil {
			selfPID := os.Getpid()
			for _, p := range procs {
				if p.PID <= 0 || p.PID == selfPID {
					continue
				}
				if strings.EqualFold(p.ExeName, name) || strings.Contains(strings.ToLower(p.ExeName), filter) {
					_ = proc.TerminatePIDWithDescendants(ctx, p.PID)
				}
			}
		}
	}
	return proc.TerminateByName(ctx, name)
}

// DefaultKillLanguageServer terminates running Antigravity language server processes.
func DefaultKillLanguageServer(ctx context.Context) error {
	cands, err := connector.QueryLanguageServerProcesses()
	if err == nil && len(cands) > 0 {
		pids := make([]int, 0, len(cands))
		for _, c := range cands {
			pids = append(pids, c.PID)
			_ = proc.TerminatePIDWithDescendants(ctx, c.PID)
		}
		connector.CleanupDaemonHubFilesForPIDs(pids)
		anyAlive := false
		for _, pid := range pids {
			if proc.IsAlive(pid) {
				anyAlive = true
				break
			}
		}
		if !anyAlive {
			return nil
		}
	}
	return defaultOsTaskKill(ctx, "language_server")
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isSameFunc(a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	va := reflect.ValueOf(a)
	vb := reflect.ValueOf(b)
	return va.Kind() == reflect.Func && vb.Kind() == reflect.Func && va.Pointer() == vb.Pointer()
}

// SyncViaGetAuthStatus calls GetAuthStatus once (failing fast if auth is invalid) and verifies GetUserStatus matches targetEmail.
func (r *SessionReloader) SyncViaGetAuthStatus(ctx context.Context, client *connector.Client, targetEmail string) (*connector.UserStatus, error) {
	if r != nil && r.AuthStatusSyncer != nil {
		return r.AuthStatusSyncer(ctx, client, targetEmail)
	}
	if client == nil {
		return nil, errors.New("connector client is nil")
	}
	sleepFn := defaultSleep
	if r != nil && r.Sleeper != nil {
		sleepFn = r.Sleeper
	}

	authStatus, aerr := client.GetAuthStatus(ctx)
	if aerr != nil {
		return nil, fmt.Errorf("GetAuthStatus failed: %w", aerr)
	}
	if authStatus == nil || !authStatus.HasValidAuth {
		if authStatus != nil && (authStatus.ErrorCode != "" || authStatus.ErrorMessage != "") {
			return nil, fmt.Errorf("language server auth invalid (%s): %s", authStatus.ErrorCode, authStatus.ErrorMessage)
		}
		return nil, errors.New("language server reports no valid auth")
	}

	want := strings.ToLower(strings.TrimSpace(targetEmail))
	deadline := time.Now().Add(4 * time.Second)
	var lastStatus *connector.UserStatus
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if ctx.Err() != nil {
			return lastStatus, ctx.Err()
		}
		userStatus, uerr := client.GetUserStatus(ctx)
		if uerr == nil && userStatus != nil {
			lastStatus = userStatus
			if want == "" || strings.EqualFold(strings.TrimSpace(userStatus.Email), want) {
				return userStatus, nil
			}
			lastErr = fmt.Errorf("RAM identity mismatch: expected %s, got %s", want, strings.TrimSpace(userStatus.Email))
		} else if uerr != nil {
			lastErr = uerr
		}
		if attempt == 4 || !time.Now().Before(deadline) {
			break
		}
		if err := sleepFn(ctx, 400*time.Millisecond); err != nil {
			return lastStatus, err
		}
	}
	if lastStatus != nil && want != "" && !strings.EqualFold(strings.TrimSpace(lastStatus.Email), want) {
		return lastStatus, fmt.Errorf("RAM identity mismatch after GetAuthStatus: expected %s, got %s", want, strings.TrimSpace(lastStatus.Email))
	}
	if lastErr != nil {
		return lastStatus, lastErr
	}
	return lastStatus, errors.New("timed out waiting for language server user status")
}

// EnsureForeground brings the Antigravity desktop window to the foreground.
func (r *SessionReloader) EnsureForeground() error {
	if r != nil && r.WindowFocuser != nil {
		return r.WindowFocuser()
	}
	return EnsureAntigravityForeground()
}

// RecycleLanguageServer restarts the language server (within RestartBudget) and waits for it to come back online.
func (r *SessionReloader) RecycleLanguageServer(ctx context.Context, targetEmail string) (*connector.ServerInfo, *connector.UserStatus, error) {
	sleepFn := defaultSleep
	if r != nil && r.Sleeper != nil {
		sleepFn = r.Sleeper
	}
	if r != nil && r.RestartBudget != nil {
		if err := r.RestartBudget.ReserveWithSleeper(ctx, sleepFn); err != nil {
			return nil, nil, err
		}
	}

	killer := DefaultKillLanguageServer
	if r != nil && r.ProcessKiller != nil {
		killer = r.ProcessKiller
	}
	discoverer := connector.DiscoverLanguageServer
	if r != nil && r.ServerDiscoverer != nil {
		discoverer = r.ServerDiscoverer
	}
	lister := defaultListLanguageServerStamps
	if r != nil && r.ProcessLister != nil {
		lister = r.ProcessLister
	}
	aliveChecker := proc.MatchesStamp
	if r != nil && r.PIDAliveChecker != nil {
		aliveChecker = r.PIDAliveChecker
	}

	// Capture old LS PIDs/stamps before killing so rediscovery verifies a fresh LS process.
	oldStampsByPID := make(map[int]proc.ProcessStamp)
	for _, st := range lister() {
		if st.PID > 0 {
			oldStampsByPID[st.PID] = st
		}
	}

	// Best-effort AuthLogout before killing LS
	if prevInfo, derr := discoverer(); derr == nil && prevInfo != nil {
		if prevInfo.PID > 0 {
			if _, exists := oldStampsByPID[prevInfo.PID]; !exists {
				if st, ok := proc.GetProcessStamp(prevInfo.PID); ok {
					oldStampsByPID[prevInfo.PID] = st
				} else {
					oldStampsByPID[prevInfo.PID] = proc.ProcessStamp{PID: prevInfo.PID}
				}
			}
		}
		_ = connector.NewClient(prevInfo).AuthLogout(ctx)
	}
	connector.InvalidateDiscoveryCache()

	if err := killer(ctx); err != nil {
		return nil, nil, fmt.Errorf("failed killing language server: %w", err)
	}

	// Wait briefly for old LS process instances to exit before rediscovery.
	if len(oldStampsByPID) > 0 {
		exitDeadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(exitDeadline) {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			anyOldAlive := false
			for _, st := range oldStampsByPID {
				if aliveChecker(st) {
					anyOldAlive = true
					break
				}
			}
			if !anyOldAlive {
				break
			}
			if err := sleepFn(ctx, 150*time.Millisecond); err != nil {
				return nil, nil, err
			}
		}
	}

	isOldLSInstance := func(pid int) bool {
		if pid <= 0 {
			return false
		}
		oldSt, existed := oldStampsByPID[pid]
		if !existed {
			return false
		}
		if oldSt.StartNano > 0 {
			if curSt, ok := proc.GetProcessStamp(pid); ok {
				return curSt.StartNano == oldSt.StartNano
			}
		}
		return aliveChecker(oldSt)
	}

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		connector.InvalidateDiscoveryCache()
		info, err := discoverer()
		if err == nil && info != nil {
			if isOldLSInstance(info.PID) {
				if err := sleepFn(ctx, 300*time.Millisecond); err != nil {
					return nil, nil, err
				}
				continue
			}
			client := connector.NewClient(info)
			userStatus, serr := r.SyncViaGetAuthStatus(ctx, client, targetEmail)
			if serr == nil {
				return info, userStatus, nil
			}
		}
		if err := sleepFn(ctx, 500*time.Millisecond); err != nil {
			return nil, nil, err
		}
	}
	return nil, nil, connector.ErrLanguageServerNotFound
}

func isExcludedAntigravityProcess(p proc.ProcessInfo, selfPID int) bool {
	if p.PID <= 0 || p.PID == selfPID {
		return true
	}
	lowerExe := strings.ToLower(strings.TrimSpace(p.ExeName))
	lowerPath := strings.ToLower(strings.TrimSpace(p.ExePath))
	if lowerExe == "antigravity-cli.exe" || lowerExe == "antigravity-cli" || lowerExe == "agy.exe" || lowerExe == "agy" {
		return true
	}
	excluded := []string{
		"antigravity-cli.exe",
		"the_companys",
		"the-company-s",
		"switchacc",
		"auto_switcher",
		"auto-switcher",
		"language_server",
	}
	for _, ex := range excluded {
		if strings.Contains(lowerExe, ex) || strings.Contains(lowerPath, ex) {
			return true
		}
	}
	return false
}

// FindAntigravityPIDs returns PIDs of running Antigravity desktop processes.
func FindAntigravityPIDs() ([]int, error) {
	procs, err := proc.FindProcesses("antigravity")
	if err != nil {
		return nil, err
	}
	selfPID := os.Getpid()
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		if isExcludedAntigravityProcess(p, selfPID) {
			continue
		}
		lower := strings.ToLower(p.ExeName)
		if strings.Contains(lower, "antigravity") {
			pids = append(pids, p.PID)
		}
	}
	return pids, nil
}

// FindAntigravityWindows returns top-level window handles belonging to Antigravity.
func FindAntigravityWindows() ([]window.Handle, error) {
	pids, _ := FindAntigravityPIDs()
	return window.FindWindowsByPIDOrTitle(pids, "Antigravity")
}

// EnsureAntigravityForeground focuses the first discovered Antigravity window if present.
func EnsureAntigravityForeground() error {
	handles, err := FindAntigravityWindows()
	if err != nil || len(handles) == 0 {
		return err
	}
	window.FocusWindow(handles[0])
	return nil
}

// GetDefaultAppStoragePath returns the Antigravity desktop app storage JSON file path.
func GetDefaultAppStoragePath() string {
	return paths.AntigravityAppStoragePath()
}

const (
	appStorageKeyLastLoginUsername = "jetski.onboarding.lastLoginUsername"
	appStorageKeyLastLoginIsGcpTos = "jetski.onboarding.lastLoginIsGcpTos"
)

// SyncAppStorageToS updates the last-logged-in email in Antigravity's app storage file if it exists.
func SyncAppStorageToS(storagePath, email string) error {
	return SyncAppStorageToSWithGcp(storagePath, email, false)
}

// SyncAppStorageToSWithGcp updates the last-logged-in username and GCP ToS flag in Antigravity's app storage file.
func SyncAppStorageToSWithGcp(storagePath, email string, isGcpTos bool) error {
	trimmedPath := strings.TrimSpace(storagePath)
	if trimmedPath == "" {
		trimmedPath = GetDefaultAppStoragePath()
	}
	normEmail := strings.ToLower(strings.TrimSpace(email))
	if trimmedPath == "" || normEmail == "" {
		return nil
	}
	raw, err := os.ReadFile(trimmedPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var root map[string]any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return err
		}
	}
	if root == nil {
		root = make(map[string]any)
	}
	root[appStorageKeyLastLoginUsername] = normEmail
	root[appStorageKeyLastLoginIsGcpTos] = strconv.FormatBool(isGcpTos)

	updated, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(trimmedPath), "app_storage_tmp_*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(updated); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpPath, trimmedPath)
		if renameErr == nil {
			success = true
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
	return fmt.Errorf("failed renaming app storage file %s: %w", trimmedPath, renameErr)
}

// ReadAppStorageLastLoginInfo reads the last-logged-in username and GCP ToS flag from Antigravity's app storage file.
func ReadAppStorageLastLoginInfo(storagePath string) (email string, isGcpTos bool, hasGcpTos bool) {
	trimmedPath := strings.TrimSpace(storagePath)
	if trimmedPath == "" {
		trimmedPath = GetDefaultAppStoragePath()
	}
	if trimmedPath == "" {
		return "", false, false
	}
	raw, err := os.ReadFile(trimmedPath)
	if err != nil {
		return "", false, false
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return "", false, false
	}
	if v, ok := root[appStorageKeyLastLoginUsername].(string); ok && strings.TrimSpace(v) != "" {
		email = strings.ToLower(strings.TrimSpace(v))
	} else {
		for _, k := range []string{"lastLoginEmail", "last_login_email", "email"} {
			if v, ok := root[k].(string); ok && strings.TrimSpace(v) != "" {
				email = strings.ToLower(strings.TrimSpace(v))
				break
			}
		}
	}
	if rawGcp, exists := root[appStorageKeyLastLoginIsGcpTos]; exists {
		switch gv := rawGcp.(type) {
		case string:
			if parsed, perr := strconv.ParseBool(strings.TrimSpace(gv)); perr == nil {
				isGcpTos = parsed
				hasGcpTos = true
			}
		case bool:
			isGcpTos = gv
			hasGcpTos = true
		}
	}
	return email, isGcpTos, hasGcpTos
}

// ReadAppStorageLastLogin reads the last-logged-in email recorded in Antigravity's app storage file.
func ReadAppStorageLastLogin(storagePath string) string {
	email, _, _ := ReadAppStorageLastLoginInfo(storagePath)
	return email
}

// ReadAppStorageLastLoginInfo reads the last-logged-in username and GCP ToS flag using this reloader's StoragePath.
func (r *SessionReloader) ReadAppStorageLastLoginInfo() (string, bool, bool) {
	if r == nil {
		return ReadAppStorageLastLoginInfo("")
	}
	return ReadAppStorageLastLoginInfo(r.StoragePath)
}

// ReadAppStorageLastLogin reads the last-logged-in email using this reloader's configured StoragePath.
func (r *SessionReloader) ReadAppStorageLastLogin() string {
	if r == nil {
		return ReadAppStorageLastLogin("")
	}
	return ReadAppStorageLastLogin(r.StoragePath)
}
