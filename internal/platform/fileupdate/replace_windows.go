//go:build windows

// Reconstructed from ceo-kit.exe (.text 0x14011a8a0..0x14011af40)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package fileupdate

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL     = windows.NewLazySystemDLL("kernel32.dll")
	procReplaceFile = kernel32DLL.NewProc("ReplaceFileW")
)

const replaceFileIgnoreMergeErrors = 0x00000002

func preservePermissions(srcPath, dstPath string) error {
	sd, err := windows.GetNamedSecurityInfo(
		srcPath,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		dstPath,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

func replace(dstPath, stagedPath string, existed bool) ([]string, error) {
	dstPtr, err := windows.UTF16PtrFromString(dstPath)
	if err != nil {
		return nil, err
	}
	stagedPtr, err := windows.UTF16PtrFromString(stagedPath)
	if err != nil {
		return nil, err
	}

	if !existed {
		if err := windows.MoveFileEx(stagedPtr, dstPtr, windows.MOVEFILE_WRITE_THROUGH); err != nil {
			return nil, err
		}
		return nil, nil
	}

	backupPath := stagedPath + ".original"
	backupPtr, err := windows.UTF16PtrFromString(backupPath)
	if err != nil {
		return nil, err
	}

	r1, _, callErr := procReplaceFile.Call(
		uintptr(unsafe.Pointer(dstPtr)),
		uintptr(unsafe.Pointer(stagedPtr)),
		uintptr(unsafe.Pointer(backupPtr)),
		replaceFileIgnoreMergeErrors,
		0,
		0,
	)
	if r1 != 0 {
		if rmErr := os.Remove(backupPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return []string{backupPath}, fmt.Errorf("remove owned backup: %w", rmErr)
		}
		return nil, nil
	}

	var recovery []string
	for _, candidate := range []string{backupPath, stagedPath} {
		if _, statErr := os.Stat(candidate); statErr == nil {
			recovery = append(recovery, candidate)
		}
	}
	return recovery, fmt.Errorf("ReplaceFileW: %w; recovery files: %v", callErr, recovery)
}
