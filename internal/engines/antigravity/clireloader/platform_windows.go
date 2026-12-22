//go:build windows

package clireloader

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"switchacc/internal/platform/proc"
)

type processBasicInformation struct {
	Reserved1       uintptr
	PebBaseAddress  uintptr
	Reserved2       [2]uintptr
	UniqueProcessId uintptr
	Reserved3       uintptr
}

var (
	ntdllMod                   = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryInformationProc = ntdllMod.NewProc("NtQueryInformationProcess")
)

func checkFileLockedPlatform(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	h, err := windows.CreateFile(
		p16,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return err == windows.ERROR_SHARING_VIOLATION || err == windows.ERROR_LOCK_VIOLATION
	}
	_ = windows.CloseHandle(h)
	return false
}

func readWorkingDirPlatform(pid int) string {
	if pid <= 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	var pbi processBasicInformation
	var retLen uint32
	r1, _, _ := procNtQueryInformationProc.Call(
		uintptr(h),
		0, // ProcessBasicInformation
		uintptr(unsafe.Pointer(&pbi)),
		unsafe.Sizeof(pbi),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if r1 != 0 || pbi.PebBaseAddress == 0 {
		return ""
	}

	// Read PEB.ProcessParameters pointer at offset 0x20 (x64)
	var procParamsPtr uintptr
	var bytesRead uintptr
	if err := windows.ReadProcessMemory(h, pbi.PebBaseAddress+0x20, (*byte)(unsafe.Pointer(&procParamsPtr)), unsafe.Sizeof(procParamsPtr), &bytesRead); err != nil || procParamsPtr == 0 {
		return ""
	}

	// RTL_USER_PROCESS_PARAMETERS.CurrentDirectory.DosPath (UNICODE_STRING at offset 0x38 on x64)
	type unicodeString struct {
		Length        uint16
		MaximumLength uint16
		_             uint32
		Buffer        uintptr
	}
	var curDir unicodeString
	if err := windows.ReadProcessMemory(h, procParamsPtr+0x38, (*byte)(unsafe.Pointer(&curDir)), unsafe.Sizeof(curDir), &bytesRead); err != nil {
		return ""
	}
	if curDir.Length == 0 || curDir.Length > 4096 || curDir.Buffer == 0 {
		return ""
	}
	buf := make([]uint16, curDir.Length/2)
	if err := windows.ReadProcessMemory(h, curDir.Buffer, (*byte)(unsafe.Pointer(&buf[0])), uintptr(curDir.Length), &bytesRead); err != nil {
		return ""
	}
	return strings.TrimRight(windows.UTF16ToString(buf), `\`)
}

func terminateGracefulPlatform(ctx context.Context, pid int, timeout time.Duration) error {
	if pid <= 0 {
		return nil
	}
	killCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		killCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return proc.TerminatePIDWithDescendants(killCtx, pid)
}

func resolveWindowsTerminalBinary() string {
	if p, err := exec.LookPath("wt.exe"); err == nil && p != "" {
		return p
	}
	return ""
}

// terminalCommand survives the short switch context after Start succeeds.
func terminalCommand(spec LaunchSpec, wt string) (*exec.Cmd, error) {
	if strings.TrimSpace(spec.BinaryPath) == "" {
		return nil, fmt.Errorf("CLI binary path is empty")
	}
	if spec.TerminalKind == TerminalWindowsTerminal && wt != "" {
		cmd := exec.Command(wt, BuildWindowsTerminalArgs(spec)...)
		if spec.WorkingDir != "" {
			cmd.Dir = spec.WorkingDir
		}
		return cmd, nil
	}
	cmd := exec.Command(spec.BinaryPath, spec.Args...)
	if spec.WorkingDir != "" {
		cmd.Dir = spec.WorkingDir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	return cmd, nil
}
func launchTerminalPlatform(ctx context.Context, spec LaunchSpec) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	wt := ""
	if spec.TerminalKind == TerminalWindowsTerminal {
		wt = resolveWindowsTerminalBinary()
	}
	cmd, err := terminalCommand(spec, wt)
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
