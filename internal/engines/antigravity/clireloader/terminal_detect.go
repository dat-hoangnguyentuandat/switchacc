package clireloader

import (
	"path/filepath"
	"strings"

	"switchacc/internal/platform/proc"
)

// TerminalKind identifies the terminal emulator hosting an Antigravity CLI process.
type TerminalKind string

const (
	TerminalWindowsTerminal TerminalKind = "windows_terminal"
	TerminalPowerShell      TerminalKind = "powershell"
	TerminalPwsh            TerminalKind = "pwsh"
	TerminalCmd             TerminalKind = "cmd"
	TerminalGitBash         TerminalKind = "git_bash"
	TerminalVSCode          TerminalKind = "vscode"
	TerminalUnknown         TerminalKind = "unknown"
)

var terminalExeMap = map[string]TerminalKind{
	"windowsterminal.exe": TerminalWindowsTerminal,
	"wt.exe":              TerminalWindowsTerminal,
	"pwsh.exe":            TerminalPwsh,
	"powershell.exe":      TerminalPowerShell,
	"cmd.exe":             TerminalCmd,
	"bash.exe":            TerminalGitBash,
	"mintty.exe":          TerminalGitBash,
	"code.exe":            TerminalVSCode,
}

var shellExeMap = map[string]TerminalKind{
	"pwsh.exe":       TerminalPwsh,
	"powershell.exe": TerminalPowerShell,
	"cmd.exe":        TerminalCmd,
	"bash.exe":       TerminalGitBash,
	"zsh":            TerminalGitBash,
	"fish":           TerminalGitBash,
}

var ignoreAncestorExes = map[string]struct{}{
	"conhost.exe":     {},
	"openconsole.exe": {},
	"explorer.exe":    {},
}

func normalizeShellBase(exe string) string {
	return strings.ToLower(strings.TrimSpace(filepath.Base(exe)))
}

func defaultTerminalKindForShell(shellBase string) TerminalKind {
	if kind, ok := shellExeMap[normalizeShellBase(shellBase)]; ok {
		return kind
	}
	return TerminalPowerShell
}

func detectAncestorTerminalKind(startPID int, byPID map[int]proc.ProcessInfo) (TerminalKind, int) {
	cur := startPID
	parentShellPID := 0
	for depth := 0; depth < 12 && cur > 0; depth++ {
		p, ok := byPID[cur]
		if !ok {
			break
		}
		base := normalizeShellBase(p.ExeName)
		if _, ignore := ignoreAncestorExes[base]; !ignore {
			if _, isShell := shellExeMap[base]; isShell && parentShellPID == 0 {
				parentShellPID = p.PID
			}
			if kind, ok := terminalExeMap[base]; ok {
				if kind == TerminalWindowsTerminal || kind == TerminalVSCode {
					return kind, parentShellPID
				}
			}
		}
		if p.ParentPID == cur || p.ParentPID <= 0 {
			break
		}
		cur = p.ParentPID
	}
	if parentShellPID > 0 {
		if sp, ok := byPID[parentShellPID]; ok {
			return defaultTerminalKindForShell(sp.ExeName), parentShellPID
		}
	}
	return TerminalUnknown, parentShellPID
}

// ClassifyParentTerminal walks the process tree upward from procInfo to classify the hosting terminal.
func ClassifyParentTerminal(procInfo proc.ProcessInfo, allProcs []proc.ProcessInfo) (TerminalKind, int) {
	byPID := make(map[int]proc.ProcessInfo, len(allProcs))
	for _, p := range allProcs {
		byPID[p.PID] = p
	}
	return detectAncestorTerminalKind(procInfo.ParentPID, byPID)
}

// EscapeWTSemicolons escapes semicolons for Windows Terminal (wt.exe) command-line arguments.
func EscapeWTSemicolons(arg string) string {
	return strings.ReplaceAll(arg, ";", `\;`)
}

// BuildWindowsTerminalArgs builds the wt.exe argument list to open a new tab running spec.
func BuildWindowsTerminalArgs(spec LaunchSpec) []string {
	args := []string{"-w", "0", "new-tab"}
	if strings.TrimSpace(spec.WorkingDir) != "" {
		args = append(args, "-d", EscapeWTSemicolons(spec.WorkingDir))
	}
	args = append(args, "--", EscapeWTSemicolons(spec.BinaryPath))
	for _, a := range spec.Args {
		args = append(args, EscapeWTSemicolons(a))
	}
	return args
}
