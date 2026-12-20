//go:build windows

// Reconstructed from ceo-kit.exe (.text 0x1401eda20..0x1401ee660)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package pathutil

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	hwndBroadcast   = 0xffff
	wmSettingChange = 0x001a
	smtoAbortIfHung = 0x0002
)

var (
	user32DLL              = windows.NewLazySystemDLL("user32.dll")
	procSendMessageTimeout = user32DLL.NewProc("SendMessageTimeoutW")
	broadcastEnvChange     = BroadcastEnvironmentChange
)

// AddUserPath ensures binDir is present in the current user's PATH environment variable.
func AddUserPath(binDir string) error {
	return addUserPathAtKey(registry.CURRENT_USER, "Environment", binDir)
}

// RemoveUserPath removes binDir from the current user's PATH environment variable.
func RemoveUserPath(binDir string) error {
	return removeUserPathAtKey(registry.CURRENT_USER, "Environment", binDir)
}

// BroadcastEnvironmentChange notifies top-level windows that environment variables changed.
func BroadcastEnvironmentChange() error {
	envPtr, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return err
	}
	var result uintptr
	r1, _, callErr := procSendMessageTimeout.Call(
		hwndBroadcast,
		wmSettingChange,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		smtoAbortIfHung,
		5000,
		uintptr(unsafe.Pointer(&result)),
	)
	if r1 == 0 {
		return fmt.Errorf("PATH saved, but environment broadcast failed: %v", callErr)
	}
	return nil
}

func addUserPathAtKey(root registry.Key, subkey, binDir string) error {
	cleanTarget := filepath.Clean(binDir)
	k, err := registry.OpenKey(root, subkey, registry.ALL_ACCESS)
	if err != nil {
		return fmt.Errorf("open registry key for user PATH failed: %w", err)
	}
	defer k.Close()

	current, _, err := k.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}

	var parts []string
	if current != "" {
		for _, part := range strings.Split(current, ";") {
			if isOwnedBinPath(part, cleanTarget) {
				continue
			}
			parts = append(parts, part)
		}
	}
	parts = append(parts, cleanTarget)
	updated := strings.Join(parts, ";")
	if updated == current {
		return nil
	}

	if err := k.SetExpandStringValue("Path", updated); err != nil {
		return err
	}
	_ = broadcastEnvChange()
	return nil
}

func removeUserPathAtKey(root registry.Key, subkey, binDir string) error {
	cleanTarget := filepath.Clean(binDir)
	k, err := registry.OpenKey(root, subkey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()

	current, _, err := k.GetStringValue("Path")
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}

	var parts []string
	for _, part := range strings.Split(current, ";") {
		if isOwnedBinPath(part, cleanTarget) {
			continue
		}
		parts = append(parts, part)
	}
	updated := strings.Join(parts, ";")
	if updated == current {
		return nil
	}

	if err := k.SetExpandStringValue("Path", updated); err != nil {
		return err
	}
	_ = broadcastEnvChange()
	return nil
}
