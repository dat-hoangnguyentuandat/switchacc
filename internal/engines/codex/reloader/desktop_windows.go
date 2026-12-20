//go:build windows

package reloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/google/uuid"
	"golang.org/x/sys/windows"

	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
)

var (
	modUser32               = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows         = modUser32.NewProc("EnumWindows")
	procGetWindowThreadPID  = modUser32.NewProc("GetWindowThreadProcessId")
	procPostMessageW        = modUser32.NewProc("PostMessageW")
	enumCloseWindowCallback = syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var pid uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == uint32(lparam) {
			const wmClose = 0x0010
			_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
		}
		return 1
	})
)

type processEntry struct {
	PID          uint32
	ParentPID    uint32
	ExeName      string
	ImagePath    string
	CreationTime time.Time
}

type windowsLaunchCandidate struct {
	Path   string
	Method string
}

type WindowsChatGPTLifecycle struct {
	authPath          string
	quiescentDelay    time.Duration
	pollInterval      time.Duration
	brokerClient      *broker.Client
	installRoot       string
	procSnapshotFn    func() ([]processEntry, error)
	treeKillFn        func(context.Context, int) error
	quiescentFn       func(context.Context, string) error
	startCmdFn        func(context.Context) error
	startThreadCmdFn  func(context.Context, string) error
	nowFunc           func() time.Time
	pipeDialerFn      func() (io.ReadWriteCloser, error)
	openThreadFn      func(context.Context, string) error
	prepareLaunchFn   func(context.Context, string, string) (broker.LaunchSession, error)
	directLaunchFn    func(context.Context, string, map[string]string) error
	shellFallbackFn   func(context.Context, string) error
	aliasCandidatesFn func() []string
}

func NewWindowsChatGPTLifecycle(authPath string) *WindowsChatGPTLifecycle {
	ap := strings.TrimSpace(authPath)
	if ap == "" {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			ap = filepath.Clean(filepath.Join(home, ".codex", "auth.json"))
		} else if prof := strings.TrimSpace(os.Getenv("USERPROFILE")); prof != "" {
			ap = filepath.Clean(filepath.Join(prof, ".codex", "auth.json"))
		}
	} else {
		ap = filepath.Clean(ap)
	}
	w := &WindowsChatGPTLifecycle{
		authPath:          ap,
		quiescentDelay:    400 * time.Millisecond,
		pollInterval:      250 * time.Millisecond,
		nowFunc:           time.Now,
		pipeDialerFn:      ipc.DialPipe,
		prepareLaunchFn:   broker.PrepareLaunchSession,
		aliasCandidatesFn: paths.CodexMSIXAliasCandidates,
	}
	w.directLaunchFn = w.launchDirectWithEnv
	return w
}

func (w *WindowsChatGPTLifecycle) SetBrokerClient(c *broker.Client) {
	if w != nil {
		w.brokerClient = c
	}
}

func (w *WindowsChatGPTLifecycle) SetInstallRoot(root string) {
	if w != nil {
		w.installRoot = strings.TrimSpace(root)
	}
}

func (w *WindowsChatGPTLifecycle) defaultSnapshot() ([]processEntry, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, err
	}

	overridePath := paths.CleanAbs(os.Getenv("CODEX_APP_PATH"))
	overrideBase := ""
	if overridePath != "" {
		overrideBase = filepath.Base(overridePath)
	}

	var entries []processEntry
	for {
		exeName := syscall.UTF16ToString(pe.ExeFile[:])
		isMatch := strings.EqualFold(exeName, "chatgpt.exe") ||
			(overrideBase != "" && strings.EqualFold(exeName, overrideBase))

		if isMatch {
			entry := processEntry{
				PID:       pe.ProcessID,
				ParentPID: pe.ParentProcessID,
				ExeName:   exeName,
			}
			if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID); err == nil {
				var buf [1024]uint16
				sz := uint32(len(buf))
				if windows.QueryFullProcessImageName(h, 0, &buf[0], &sz) == nil {
					entry.ImagePath = syscall.UTF16ToString(buf[:sz])
				}
				var ct, et, kt, ut windows.Filetime
				if windows.GetProcessTimes(h, &ct, &et, &kt, &ut) == nil {
					entry.CreationTime = time.Unix(0, ct.Nanoseconds())
				}
				_ = windows.CloseHandle(h)
			}
			entries = append(entries, entry)
		}

		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return entries, nil
}

func (w *WindowsChatGPTLifecycle) findRootProcess() (processEntry, bool, error) {
	var entries []processEntry
	var err error
	if w.procSnapshotFn != nil {
		entries, err = w.procSnapshotFn()
	} else {
		entries, err = w.defaultSnapshot()
	}
	if err != nil {
		return processEntry{}, false, err
	}

	overridePath := paths.CleanAbs(os.Getenv("CODEX_APP_PATH"))
	overrideBase := ""
	if overridePath != "" {
		overrideBase = filepath.Base(overridePath)
	}

	var matched []processEntry
	byPID := make(map[uint32]processEntry, len(entries))
	for _, e := range entries {
		isCodex := false
		if overridePath != "" && strings.EqualFold(paths.CleanAbs(e.ImagePath), overridePath) {
			isCodex = true
		} else if overrideBase != "" && strings.EqualFold(e.ExeName, overrideBase) {
			isCodex = true
		} else if strings.EqualFold(e.ExeName, "chatgpt.exe") {
			if e.ImagePath == "" || strings.Contains(strings.ToLower(e.ImagePath), "openai.codex_") {
				isCodex = true
			}
		}
		if isCodex {
			matched = append(matched, e)
			byPID[e.PID] = e
		}
	}
	if len(matched) == 0 {
		return processEntry{}, false, nil
	}

	best := matched[0]
	for _, e := range matched {
		if _, parentInSet := byPID[e.ParentPID]; !parentInSet {
			best = e
			break
		}
		if !e.CreationTime.IsZero() && (best.CreationTime.IsZero() || e.CreationTime.Before(best.CreationTime)) {
			best = e
		}
	}
	return best, true, nil
}

func (w *WindowsChatGPTLifecycle) isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}

func (w *WindowsChatGPTLifecycle) IsRunning(_ context.Context) (bool, int, error) {
	entry, ok, err := w.findRootProcess()
	if err != nil {
		return false, 0, err
	}
	if !ok {
		return false, 0, nil
	}
	return true, int(entry.PID), nil
}

func (w *WindowsChatGPTLifecycle) Stop(ctx context.Context, pid int) error {
	if pid <= 0 {
		return nil
	}
	if w.treeKillFn != nil {
		return w.treeKillFn(ctx, pid)
	}

	// Send WM_CLOSE gracefully first
	_, _, _ = procEnumWindows.Call(enumCloseWindowCallback, uintptr(uint32(pid)))

	if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid)); err == nil {
		_, _ = windows.WaitForSingleObject(h, 3000)
		_ = windows.CloseHandle(h)
	}

	if w.isPIDAlive(pid) {
		cmd := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		proc.ConfigureHiddenCommand(cmd)
		_ = cmd.Run()
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !w.isPIDAlive(pid) {
			return nil
		}
		t := time.NewTimer(w.pollInterval)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
	if w.isPIDAlive(pid) {
		return errors.New("Desktop did not stop")
	}
	return nil
}

func (w *WindowsChatGPTLifecycle) Quiescent(ctx context.Context, authPath string) error {
	if w.quiescentFn != nil {
		return w.quiescentFn(ctx, authPath)
	}
	if w.quiescentDelay > 0 {
		t := time.NewTimer(w.quiescentDelay)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
	if strings.TrimSpace(authPath) == "" {
		return nil
	}
	if _, err := os.Stat(authPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	ptr, err := windows.UTF16PtrFromString(authPath)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(ptr, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
		return err
	}
	_ = windows.CloseHandle(h)
	return nil
}

func windowsPathExistsAsFileOrAlias(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	info, err := os.Lstat(trimmed)
	return err == nil && !info.IsDir()
}

func (w *WindowsChatGPTLifecycle) resolveDirectLaunchCandidates() []windowsLaunchCandidate {
	var out []windowsLaunchCandidate
	seen := make(map[string]struct{})
	add := func(raw, method string) {
		cleaned := paths.CleanAbs(raw)
		if cleaned == "" {
			return
		}
		key := strings.ToLower(cleaned)
		if _, dup := seen[key]; dup {
			return
		}
		if !windowsPathExistsAsFileOrAlias(cleaned) {
			return
		}
		seen[key] = struct{}{}
		out = append(out, windowsLaunchCandidate{Path: cleaned, Method: method})
	}

	if w.aliasCandidatesFn != nil {
		for _, p := range w.aliasCandidatesFn() {
			method := "msix_root_alias"
			if strings.Contains(strings.ToLower(p), "openai.codex_2p2nqsd0c76g0") {
				method = "msix_pkg_alias"
			}
			add(p, method)
		}
	}
	if envPath := strings.TrimSpace(os.Getenv("CODEX_APP_PATH")); envPath != "" {
		add(envPath, "codex_app_path")
	}
	return out
}

func (w *WindowsChatGPTLifecycle) launchDirectWithEnv(_ context.Context, exePath string, envOverrides map[string]string) error {
	cmd := exec.Command(exePath)
	proc.ConfigureHiddenCommand(cmd)
	cmd.Env = mergeEnvOverrides(os.Environ(), envOverrides)
	if err := cmd.Start(); err != nil {
		return err
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func (w *WindowsChatGPTLifecycle) launchShellFallback(ctx context.Context, threadID string) error {
	if w.shellFallbackFn != nil {
		return w.shellFallbackFn(ctx, threadID)
	}
	target := `shell:AppsFolder\OpenAI.Codex_2p2nqsd0c76g0!App`
	if strings.TrimSpace(threadID) != "" {
		target = fmt.Sprintf("codex://threads/%s", strings.TrimSpace(threadID))
	}
	cmd := exec.CommandContext(ctx, "cmd.exe", "/c", "start", "", target)
	proc.ConfigureHiddenCommand(cmd)
	return cmd.Run()
}

func (w *WindowsChatGPTLifecycle) Start(ctx context.Context) (model.RestartInfo, error) {
	return w.StartWithThread(ctx, "")
}

func (w *WindowsChatGPTLifecycle) StartWithThread(ctx context.Context, threadID string) (model.RestartInfo, error) {
	now := w.nowFunc
	if now == nil {
		now = time.Now
	}
	issuedAt := now().UTC()
	codexHome := codexHomeFromAuthPath(w.authPath)

	// Custom test hook path
	if strings.TrimSpace(threadID) != "" && w.startThreadCmdFn != nil {
		if err := w.startThreadCmdFn(ctx, threadID); err != nil {
			return model.RestartInfo{}, err
		}
		return w.waitForStartedProcess(ctx, issuedAt, model.RestartModeLaunch, "test_hook", false, "", broker.LaunchSession{}, "")
	}
	if w.startCmdFn != nil {
		if err := w.startCmdFn(ctx); err != nil {
			return model.RestartInfo{}, err
		}
		return w.waitForStartedProcess(ctx, issuedAt, model.RestartModeLaunch, "test_hook", false, "", broker.LaunchSession{}, threadID)
	}

	var launchSession broker.LaunchSession
	var brokerWarning string
	brokerReady := false
	if w.prepareLaunchFn != nil && codexHome != "" {
		ls, err := w.prepareLaunchFn(ctx, codexHome, w.installRoot)
		if err != nil {
			brokerWarning = fmt.Sprintf("broker staging failed: %v", err)
		} else {
			launchSession = ls
			brokerReady = true
		}
	}

	candidates := w.resolveDirectLaunchCandidates()
	var launchErrors []string
	for _, cand := range candidates {
		var env map[string]string
		if brokerReady {
			env = launchSession.EnvOverrides
		}
		if err := w.directLaunchFn(ctx, cand.Path, env); err != nil {
			launchErrors = append(launchErrors, fmt.Sprintf("%s: %v", cand.Method, err))
			continue
		}
		info, err := w.waitForStartedProcess(ctx, issuedAt, model.RestartModeLaunch, cand.Method, brokerReady, brokerWarning, launchSession, threadID)
		if err == nil {
			return info, nil
		}
		launchErrors = append(launchErrors, fmt.Sprintf("%s: %v", cand.Method, err))
	}

	// Shell fallback (broker cannot attach via shell:AppsFolder)
	if codexHome != "" {
		_ = broker.ClearActiveSession(codexHome)
	}
	if err := w.launchShellFallback(ctx, threadID); err != nil {
		if len(launchErrors) == 0 {
			launchErrors = append(launchErrors, "no direct AppExecutionAlias or CODEX_APP_PATH found")
		}
		return model.RestartInfo{}, fmt.Errorf("Desktop did not start: failed to start via direct tiers and shell fallback: %v (%s)", err, strings.Join(launchErrors, "; "))
	}

	warn := "codex-broker not attached (fallback shell:AppsFolder; enable App Execution Alias)"
	if brokerWarning != "" {
		warn = fmt.Sprintf("codex-broker not attached (fallback shell:AppsFolder; %s)", brokerWarning)
	}
	return w.waitForStartedProcess(ctx, issuedAt, model.RestartModeLaunch, "shell_appsfolder", false, warn, broker.LaunchSession{}, "")
}

func (w *WindowsChatGPTLifecycle) waitForStartedProcess(
	ctx context.Context,
	issuedAt time.Time,
	mode model.RestartMode,
	method string,
	brokerAttached bool,
	brokerWarning string,
	launchSession broker.LaunchSession,
	openThreadAfter string,
) (model.RestartInfo, error) {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		entry, ok, err := w.findRootProcess()
		if err == nil && ok && entry.PID > 0 {
			if brokerAttached && launchSession.MetaPath != "" {
				updateActiveSessionPID(launchSession, int(entry.PID))
			}
			if strings.TrimSpace(openThreadAfter) != "" {
				_ = w.OpenThread(ctx, openThreadAfter)
			}
			return model.RestartInfo{
				PID:            int(entry.PID),
				IssuedAt:       issuedAt,
				Mode:           mode,
				BrokerAttached: brokerAttached,
				LaunchMethod:   method,
				BrokerWarning:  brokerWarning,
			}, nil
		}
		t := time.NewTimer(w.pollInterval)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return model.RestartInfo{}, ctx.Err()
		}
	}
	return model.RestartInfo{}, errors.New("Desktop did not start")
}

func (w *WindowsChatGPTLifecycle) Probe(ctx context.Context) (DesktopState, error) {
	entry, running, err := w.findRootProcess()
	if err != nil {
		return DesktopState{}, err
	}
	st := DesktopState{
		Running:  running,
		PID:      int(entry.PID),
		AuthPath: w.authPath,
		Backend:  "desktop",
		Ready:    running,
	}
	if running {
		st.ProcessKey = fmt.Sprintf("%d:%d", entry.PID, entry.CreationTime.UnixNano())
	}

	if w.authPath != "" {
		if raw, err := os.ReadFile(w.authPath); err == nil {
			if email, accID, valErr := model.ValidateAuth(raw); valErr == nil {
				st.Email = email
				st.AccountID = accID
			}
		}
	}
	if running && w.brokerClient != nil {
		if brokerEmail := probeBrokerEmailBestEffort(ctx, w.brokerClient); brokerEmail != "" {
			st.Email = brokerEmail
		}
	}
	return st, nil
}

func (w *WindowsChatGPTLifecycle) WaitPipeReady(ctx context.Context, pid int, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if w.brokerClient != nil {
		_, _, err := w.brokerClient.WaitReadyAndVerifyAccount(ctx, "", timeout, func() (bool, int) {
			if pid <= 0 {
				return true, 0
			}
			return w.isPIDAlive(pid), pid
		})
		if err == nil {
			return nil
		}
	}

	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	dial := w.pipeDialerFn
	if dial == nil {
		dial = ipc.DialPipe
	}

	for {
		if pid > 0 && !w.isPIDAlive(pid) {
			return errors.New("desktop process exited unexpectedly")
		}
		if conn, err := dial(); err == nil && conn != nil {
			reqID := uuid.NewString()
			frame := fmt.Sprintf(`{"type":"request","requestId":"%s","sourceClientId":"initializing-client","method":"initialize","params":{"clientType":"cli"}}`, reqID)
			wErr := ipc.WriteFrameContext(ctx, conn, []byte(frame))
			var rErr error
			if wErr == nil {
				var respBytes []byte
				respBytes, rErr = ipc.ReadFrameContext(ctx, conn)
				if rErr == nil {
					var probe map[string]any
					if json.Unmarshal(respBytes, &probe) == nil {
						_ = conn.Close()
						return nil
					}
				}
			}
			_ = conn.Close()
		}
		if time.Now().After(deadline) {
			return errors.New("timeout waiting for codex-ipc named pipe")
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (w *WindowsChatGPTLifecycle) OpenThread(ctx context.Context, threadID string) error {
	if w.openThreadFn != nil {
		return w.openThreadFn(ctx, threadID)
	}
	parsed, err := uuid.Parse(strings.TrimSpace(threadID))
	if err != nil {
		return fmt.Errorf("invalid canonical UUID for thread %s: %w", threadID, err)
	}
	uri := fmt.Sprintf("codex://threads/%s", parsed.String())
	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	uriPtr, err := windows.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verbPtr, uriPtr, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("ShellExecute failed for %s: %w", uri, err)
	}
	return nil
}

func (w *WindowsChatGPTLifecycle) VerifyIdentity(ctx context.Context, pid int, expectedEmail string) (bool, error) {
	if w.brokerClient != nil {
		_, _, err := w.brokerClient.WaitReadyAndVerifyAccount(ctx, expectedEmail, 15*time.Second, func() (bool, int) {
			if pid <= 0 {
				return true, 0
			}
			return w.isPIDAlive(pid), pid
		})
		if err == nil {
			return true, nil
		}
	}
	if err := w.WaitPipeReady(ctx, pid, 15*time.Second); err != nil {
		return false, err
	}
	return true, nil
}
