package clireloader

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
)

// CLIInstance describes a running Antigravity CLI (agy) process captured before an account switch.
type CLIInstance struct {
	PID            int          `json:"pid"`
	StartNano      int64        `json:"start_nano,omitempty"`
	ParentShellPID int          `json:"parent_shell_pid,omitempty"`
	TerminalKind   TerminalKind `json:"terminal_kind"`
	BinaryPath     string       `json:"binary_path"`
	WorkingDir     string       `json:"working_dir"`
	PreservedFlags []string     `json:"preserved_flags,omitempty"`
	ConversationID string       `json:"conversation_id,omitempty"`
}

// LaunchSpec describes how to relaunch an Antigravity CLI instance in a terminal.
type LaunchSpec struct {
	TerminalKind TerminalKind
	BinaryPath   string
	WorkingDir   string
	Args         []string
}

// Reloader captures, stops, and relaunches Antigravity CLI instances across account switches.
type Reloader struct {
	CLIDataDir       string
	ProcessLister    func() ([]proc.ProcessInfo, error)
	ProcessKiller    func(context.Context, int, time.Duration) error
	WorkingDirReader func(int) string
	FileLockChecker  func(string) bool
	TerminalLauncher func(context.Context, LaunchSpec) error
	BinaryResolver   func() string
	Sleeper          func(context.Context, time.Duration) error
}

// NewReloader creates a Reloader with default Windows platform hooks.
func NewReloader() *Reloader {
	return &Reloader{
		CLIDataDir:       paths.AntigravityCLIDataDir(),
		ProcessLister:    func() ([]proc.ProcessInfo, error) { return proc.FindProcesses("") },
		ProcessKiller:    terminateGracefulPlatform,
		WorkingDirReader: readWorkingDirPlatform,
		FileLockChecker:  checkFileLockedPlatform,
		TerminalLauncher: launchTerminalPlatform,
		Sleeper:          defaultSleep,
	}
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

// Sleep pauses for d using the reloader's configured Sleeper.
func (r *Reloader) Sleep(ctx context.Context, d time.Duration) error {
	if r != nil && r.Sleeper != nil {
		return r.Sleeper(ctx, d)
	}
	return defaultSleep(ctx, d)
}

func (r *Reloader) cliDataDir() string {
	if r != nil && strings.TrimSpace(r.CLIDataDir) != "" {
		return strings.TrimSpace(r.CLIDataDir)
	}
	return paths.AntigravityCLIDataDir()
}

func isLiveCLITestAllowed() bool {
	return true
}

func (r *Reloader) listProcesses() ([]proc.ProcessInfo, error) {
	if r != nil && r.ProcessLister != nil {
		return r.ProcessLister()
	}
	return proc.FindProcesses("")
}

func (r *Reloader) killProcess(ctx context.Context, pid int, timeout time.Duration) error {
	if r != nil && r.ProcessKiller != nil {
		return r.ProcessKiller(ctx, pid, timeout)
	}
	return terminateGracefulPlatform(ctx, pid, timeout)
}

func (r *Reloader) readWorkingDir(pid int) string {
	if r != nil && r.WorkingDirReader != nil {
		return r.WorkingDirReader(pid)
	}
	return readWorkingDirPlatform(pid)
}

func (r *Reloader) checkFileLock(path string) bool {
	if r != nil && r.FileLockChecker != nil {
		return r.FileLockChecker(path)
	}
	return checkFileLockedPlatform(path)
}

func (r *Reloader) launchTerminal(ctx context.Context, spec LaunchSpec) error {
	if r != nil && r.TerminalLauncher != nil {
		return r.TerminalLauncher(ctx, spec)
	}
	return launchTerminalPlatform(ctx, spec)
}

func (r *Reloader) resolveBinaryPath() string {
	if r != nil && r.BinaryResolver != nil {
		if p := strings.TrimSpace(r.BinaryResolver()); p != "" {
			return p
		}
	}
	cands := paths.AntigravityCLIBinaryCandidates()
	if len(cands) > 0 {
		return cands[0]
	}
	return "agy.exe"
}

func baseExeLower(name string) string {
	return strings.ToLower(strings.TrimSpace(filepath.Base(name)))
}

func isAgyProcess(p proc.ProcessInfo) bool {
	base := baseExeLower(p.ExeName)
	if base == "agy.exe" || base == "agy" || base == "antigravity-cli.exe" {
		return true
	}
	lowerCmd := strings.ToLower(p.CommandLine)
	return strings.Contains(lowerCmd, `\agy.exe`) || strings.Contains(lowerCmd, `/agy.exe`)
}

// HasRunningCLI reports whether at least one Antigravity CLI process is currently running.
func (r *Reloader) HasRunningCLI() bool {
	procs, err := r.listProcesses()
	if err != nil {
		return false
	}
	for _, p := range procs {
		if isAgyProcess(p) {
			return true
		}
	}
	return false
}

// ActiveModelHint returns any --model/-m flag passed to a running Antigravity CLI process.
func (r *Reloader) ActiveModelHint() string {
	procs, err := r.listProcesses()
	if err != nil {
		return ""
	}
	for _, p := range procs {
		if !isAgyProcess(p) {
			continue
		}
		_, _, flags := ParseCLICommandLine(p.CommandLine)
		for i := 0; i < len(flags); i++ {
			if (flags[i] == "--model" || flags[i] == "-m") && i+1 < len(flags) {
				return strings.TrimSpace(flags[i+1])
			}
			if strings.HasPrefix(flags[i], "--model=") {
				return strings.TrimSpace(strings.TrimPrefix(flags[i], "--model="))
			}
		}
	}
	return ""
}
