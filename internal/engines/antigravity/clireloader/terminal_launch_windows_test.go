//go:build windows

package clireloader

import (
	"golang.org/x/sys/windows"
	"reflect"
	"testing"
)

func TestTerminalLaunchCommandMatrix(t *testing.T) {
	const bin = `C:\Tools With Space\agy.exe`
	const project = `C:\Dự án; One`
	for _, kind := range []TerminalKind{TerminalWindowsTerminal, TerminalPowerShell, TerminalPwsh, TerminalCmd, TerminalGitBash, TerminalUnknown} {
		for _, wt := range []string{"", `C:\Terminal\wt.exe`} {
			spec := LaunchSpec{TerminalKind: kind, BinaryPath: bin, WorkingDir: project, Args: []string{"--conversation", "A", "-i", "continue 'task'; & value"}}
			cmd, err := terminalCommand(spec, wt)
			if err != nil {
				t.Fatal(err)
			}
			if cmd.Dir != project || cmd.Cancel != nil {
				t.Fatalf("directory/lifetime %s", kind)
			}
			if kind == TerminalWindowsTerminal && wt != "" {
				if !reflect.DeepEqual(cmd.Args[1:], BuildWindowsTerminalArgs(spec)) {
					t.Fatal("WT argument boundaries changed")
				}
			} else {
				if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NEW_CONSOLE == 0 {
					t.Fatalf("console missing for %s", kind)
				}
				if !reflect.DeepEqual(cmd.Args[1:], spec.Args) {
					t.Fatal("direct argument boundaries changed")
				}
			}
		}
	}
	if _, err := terminalCommand(LaunchSpec{}, ""); err == nil {
		t.Fatal("empty binary accepted")
	}
}
