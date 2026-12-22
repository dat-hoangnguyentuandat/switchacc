//go:build windows

package webui

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"syscall"
)

func quoteWindowsArgument(s string) string { return syscall.EscapeArg(s) }
func startLaunchProcess(s launchSpec) error {
	cmd := exec.Command(s.Binary, s.Args...)
	cmd.Dir = s.Directory
	if s.Console || s.CommandLine != "" {
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: s.CommandLine}
		if s.Console {
			cmd.SysProcAttr.CreationFlags = windows.CREATE_NEW_CONSOLE
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
