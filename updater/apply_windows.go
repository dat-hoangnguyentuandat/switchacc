// Reconstructed from switchacc.exe (.text 0x140b8dae0..0x140b8dc80)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

//go:build windows

package updater

import (
	"os/exec"
	"syscall"
)

const (
	winCreateNewProcessGroup = 0x00000200
	winCreateNoWindow        = 0x08000000
)

func startDetachedPowerShellFile(scriptPath string) error {
	cmd := exec.Command(
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy",
		"Bypass",
		"-WindowStyle",
		"Hidden",
		"-File",
		scriptPath,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: winCreateNoWindow | winCreateNewProcessGroup,
	}
	return cmd.Start()
}

func relaunchUpgradedApp(mode InstallMode, installRoot, relaunchExePath string) error {
	return ErrUnsupportedPlatform
}
