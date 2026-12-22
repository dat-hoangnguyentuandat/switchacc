package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"switchacc/internal/core/storage"
	agauto "switchacc/internal/engines/antigravity/automation"
	agcli "switchacc/internal/engines/antigravity/clireloader"
	agmgr "switchacc/internal/engines/antigravity/manager"
	agtel "switchacc/internal/engines/antigravity/telemetry"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
	"time"
)

type launchSpec struct {
	VerifyBinary string
	Binary       string
	Args         []string
	Directory    string
	Console      bool
	CommandLine  string
}
type launchOperations struct {
	candidates        func(string, bool) []string
	lookPath          func(string) (string, error)
	exists            func(string) bool
	start             func(launchSpec) error
	processes         func() ([]proc.ProcessInfo, error)
	timeout, timeStep time.Duration
}

func (b *Backend) launchOperations() launchOperations {
	op := launchOperations{
		candidates: func(target string, desktop bool) []string {
			if target == "ag" {
				if desktop {
					return paths.AntigravityAppBinaryCandidates()
				}
				return paths.AntigravityCLIBinaryCandidates()
			}
			return paths.CodexBinaryCandidates()
		},
		lookPath:  exec.LookPath,
		exists:    func(p string) bool { v, err := os.Stat(p); return err == nil && !v.IsDir() },
		start:     startLaunchProcess,
		processes: func() ([]proc.ProcessInfo, error) { return proc.FindProcesses("") },
		timeout:   8 * time.Second, timeStep: 150 * time.Millisecond,
	}
	if o := b.launchOps; o != nil {
		if o.candidates != nil {
			op.candidates = o.candidates
		}
		if o.lookPath != nil {
			op.lookPath = o.lookPath
		}
		if o.exists != nil {
			op.exists = o.exists
		}
		if o.start != nil {
			op.start = o.start
		}
		if o.processes != nil {
			op.processes = o.processes
		}
		if o.timeout > 0 {
			op.timeout = o.timeout
		}
		if o.timeStep > 0 {
			op.timeStep = o.timeStep
		}
	}
	return op
}
func (op launchOperations) resolveCLI(target string) (string, error) {
	for _, p := range op.candidates(target, false) {
		if op.exists(p) {
			return p, nil
		}
	}
	name := "agy"
	if target == "codex" {
		name = "codex"
	}
	if p, err := op.lookPath(name); err == nil && op.exists(p) {
		return p, nil
	}
	return "", fmt.Errorf("Không tìm thấy %s CLI. Kiểm tra đường dẫn cài đặt hoặc PATH.", name)
}
func sameLaunchBinary(p proc.ProcessInfo, binary string) bool {
	if !filepath.IsAbs(binary) {
		return strings.EqualFold(p.ExeName, filepath.Base(binary)) || strings.EqualFold(filepath.Base(p.ExePath), filepath.Base(binary))
	}
	if p.ExePath != "" {
		return strings.EqualFold(filepath.Clean(p.ExePath), filepath.Clean(binary))
	}
	return strings.EqualFold(p.ExeName, filepath.Base(binary))
}
func (op launchOperations) runVerified(ctx context.Context, spec launchSpec, expected string, allowExisting bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	before, err := op.processes()
	if err != nil {
		return fmt.Errorf("Không kiểm tra được tiến trình trước khi mở: %w", err)
	}
	old := make(map[proc.ProcessStamp]bool)
	for _, p := range before {
		old[proc.ProcessStamp{PID: p.PID, StartNano: p.StartNano}] = true
	}
	if err = op.start(spec); err != nil {
		return err
	}
	deadline := time.NewTimer(op.timeout)
	defer deadline.Stop()
	tick := time.NewTicker(op.timeStep)
	defer tick.Stop()
	for {
		running, err := op.processes()
		if err != nil {
			return fmt.Errorf("Đã gửi lệnh mở nhưng chưa xác minh được tiến trình: %w", err)
		}
		for _, p := range running {
			if sameLaunchBinary(p, expected) && (allowExisting || !old[proc.ProcessStamp{PID: p.PID, StartNano: p.StartNano}]) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("Đã gửi lệnh mở nhưng chưa thấy tiến trình %s hoạt động", filepath.Base(expected))
		case <-tick.C:
		}
	}
}
func powershellLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func terminalLaunchSpec(op launchOperations, term, dir, command, binary string) (launchSpec, error) {
	term = strings.ToLower(strings.TrimSpace(term))
	expression := command
	if binary != "" {
		expression = "& " + powershellLiteral(binary)
	}
	shell := "powershell.exe"
	switch strings.ToLower(term) {
	case "pwsh":
		shell = "pwsh.exe"
	case "cmd":
		shell = "cmd.exe"
	}
	path, err := op.lookPath(shell)
	if err != nil {
		return launchSpec{}, fmt.Errorf("Không tìm thấy terminal %s: %w", shell, err)
	}
	args := []string{"-NoExit"}
	if strings.EqualFold(shell, "cmd.exe") {
		args = []string{"/D", "/K"}
		if binary != "" {
			expression = "\"\"" + binary + "\"\""
		}
	} else if expression != "" {
		args = append(args, "-Command")
	}
	if expression != "" {
		args = append(args, expression)
	}
	spec := launchSpec{Binary: path, Args: args, Directory: dir, Console: true, VerifyBinary: path}
	if strings.EqualFold(shell, "cmd.exe") && expression != "" {
		spec.CommandLine = quoteWindowsArgument(path) + " /D /K " + expression
	}
	if term == "wt" {
		wt, err := op.lookPath("wt.exe")
		if err != nil {
			return launchSpec{}, fmt.Errorf("Không tìm thấy Windows Terminal: %w", err)
		}
		spec = launchSpec{Binary: wt, Args: agcli.BuildWindowsTerminalArgs(agcli.LaunchSpec{BinaryPath: path, WorkingDir: dir, Args: args}), Directory: dir, VerifyBinary: path}
	}
	return spec, nil
}
func (b *Backend) launchDefaultTerminal(ctx context.Context, target, command string) error {
	dir := b.agStoreDir
	if target == "codex" {
		dir = b.cxStoreDir
	}
	if target == "root" {
		dir, _ = os.Getwd()
	}
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	term := b.launchTerminalPreference()
	op := b.launchOperations()
	binary := ""
	if (target == "ag" && (command == "" || command == "agy")) || (target == "codex" && (command == "" || command == "codex")) {
		var err error
		binary, err = op.resolveCLI(target)
		if err != nil {
			return err
		}
	}
	spec, err := terminalLaunchSpec(op, term, dir, command, binary)
	if err != nil {
		return err
	}
	expected := binary
	if expected == "" {
		expected = spec.VerifyBinary
		if expected == "" {
			expected = spec.Binary
		}
	}
	if binary != "" {
		// Native CLI processes may be children of PATH shims or script wrappers.
		if target == "ag" {
			expected = "agy.exe"
		} else if target == "codex" {
			expected = "codex.exe"
		}
	}

	if err = op.runVerified(ctx, spec, expected, false); err != nil {
		return err
	}
	b.appendAppLog("INFO", fmt.Sprintf("Đã mở terminal %s cho %s", term, target))
	return nil
}
func (b *Backend) withLaunchAccount(ctx context.Context, target, email string, launch func() error) error {
	if strings.TrimSpace(email) == "" {
		return launch()
	}
	if target != "ag" {
		return errors.New("Không hỗ trợ chọn tài khoản cho ứng dụng này")
	}
	if b.agMgr == nil {
		return errors.New("Antigravity engine chưa sẵn sàng")
	}
	if b.agAutoCtrl != nil {
		b.agAutoCtrl.BeginManualSwitch()
		defer b.agAutoCtrl.EndManualSwitch()
	}
	gate := b.agSwitchGate
	if gate == nil {
		gate = agauto.NewSwitchGate(agauto.GetDefaultSwitchGateName())
	}
	return agauto.ExecuteSwitchWithGate(ctx, gate, func(ctx context.Context) error {
		return ensureLaunchAccount(ctx, email, func(ctx context.Context) (string, error) {
			overview, err := b.agMgr.SyncAndGetAccountStates(ctx)
			if err != nil {
				return "", err
			}
			if overview == nil {
				return "", errors.New("Không đọc được tài khoản đang sử dụng")
			}
			return overview.ActiveEmail, nil
		}, func(ctx context.Context, email string) error {
			free := false
			if q, ok := b.agCache.Get(email); ok {
				free = agtel.NormalizeTier(q.Tier) == agtel.TierFree
			}
			_, err := b.agMgr.SwitchAccountWithOptions(ctx, email, agmgr.SwitchOptions{IsFreeAccount: free, TimelineDir: storage.ResolveLogsDir()})
			return err
		}, launch)
	})
}
func (b *Backend) handleOpenTerminal(w http.ResponseWriter, r *http.Request) {
	var req struct{ Target, Command, Email string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	if req.Target != "ag" && req.Target != "codex" && req.Target != "root" {
		http.Error(w, "Unknown target", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	err := b.withLaunchAccount(ctx, req.Target, req.Email, func() error { return b.launchDefaultTerminal(ctx, req.Target, strings.TrimSpace(req.Command)) })
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "terminal": b.launchTerminalPreference(), "message": "Đã xác nhận tiến trình CLI/terminal hoạt động"})
}
func (b *Backend) handleLaunchApp(w http.ResponseWriter, r *http.Request) {
	var req struct{ Target, Email string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	if req.Target != "ag" && req.Target != "codex" {
		http.Error(w, "Unknown target", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	message := ""
	err := b.withLaunchAccount(ctx, req.Target, req.Email, func() error {
		if req.Target == "codex" && b.cxDesktop != nil {
			startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			_, err := b.cxDesktop.Start(startCtx)
			cancel()
			if err == nil {
				message = "Đã khởi chạy Codex Desktop"
				return nil
			}
		}
		var desktopErrors []error
		if req.Target == "ag" {
			op := b.launchOperations()
			for _, path := range op.candidates("ag", true) {
				if !op.exists(path) {
					continue
				}
				if err := op.runVerified(ctx, launchSpec{Binary: path, Directory: filepath.Dir(path)}, path, true); err == nil {
					message = "Đã xác nhận Antigravity Desktop hoạt động"
					return nil
				} else {
					desktopErrors = append(desktopErrors, err)
				}
			}
		}
		if err := b.launchDefaultTerminal(ctx, req.Target, ""); err != nil {
			return fmt.Errorf("Không mở được desktop hoặc CLI: %w", errors.Join(append(desktopErrors, err)...))
		}
		message = "Không mở được Desktop, đã xác nhận CLI hoạt động"
		return nil
	})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	b.appendAppLog("INFO", message)
	writeJSON(w, map[string]any{"ok": true, "message": message})
}

func (b *Backend) launchTerminalPreference() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.prefs.GetDefaultTerminal()
}

func ensureLaunchAccount(ctx context.Context, email string, current func(context.Context) (string, error), switchTo func(context.Context, string) error, launch func() error) error {
	email = strings.TrimSpace(email)
	active, err := current(ctx)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(active), email) {
		if err = switchTo(ctx, email); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = launch(); err != nil {
		return fmt.Errorf("Tài khoản %s đã được chọn, nhưng mở ứng dụng thất bại: %w", email, err)
	}
	return nil
}
