//go:build windows

// Reconstructed from ceo-kit.exe (.text 0x140119c80..0x14011a8a0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package fileupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const (
	defaultLockTimeout = 10 * time.Second
	lockPollInterval   = 50 * time.Millisecond
)

func rejectReparse(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("refusing reparse point: %s", path)
	}
	return nil
}

func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(abs)
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err == nil {
		dir = resolvedDir
	}
	f, err := os.OpenFile(dir, os.O_RDONLY, 0)
	if err == nil {
		defer f.Close()
		buf := make([]uint16, 1024)
		const volumeNameDOS = 0x0
		n, gErr := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &buf[0], uint32(len(buf)), volumeNameDOS)
		if gErr == nil && n > 0 {
			if int(n) >= len(buf) {
				return "", fmt.Errorf("canonical path too long")
			}
			finalDir := windows.UTF16ToString(buf[:n])
			finalDir = strings.TrimPrefix(finalDir, `\\?\`)
			dir = finalDir
		}
	}
	return filepath.Join(dir, filepath.Base(abs)), nil
}

func windowsMutexName(identity string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(identity)))
	return fmt.Sprintf(`Global\ceo-kit-%x`, sum[:16])
}

// WithLock acquires a cross-process named Windows mutex for identity and runs fn.
func WithLock(ctx context.Context, identity string, fn func() error) error {
	if ctx == nil {
		ctx = context.Background()
	}

	var sa *windows.SecurityAttributes
	if tok := windows.GetCurrentProcessToken(); tok != 0 {
		if user, err := tok.GetTokenUser(); err == nil && user != nil && user.User.Sid != nil {
			sddl := "D:P(A;;GA;;;" + user.User.Sid.String() + ")"
			if sd, err := windows.SecurityDescriptorFromString(sddl); err == nil {
				sa = &windows.SecurityAttributes{
					Length:             uint32(32),
					SecurityDescriptor: sd,
				}
			}
		}
	}

	namePtr, err := windows.UTF16PtrFromString(windowsMutexName(identity))
	if err != nil {
		return err
	}
	handle, err := windows.CreateMutex(sa, false, namePtr)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	if handle == 0 {
		return fmt.Errorf("create mutex failed: %w", err)
	}
	defer windows.CloseHandle(handle)

	deadline := time.Now().Add(defaultLockTimeout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("lock timeout: %s", identity)
		}
		status, waitErr := windows.WaitForSingleObject(handle, uint32(lockPollInterval/time.Millisecond))
		switch status {
		case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
			defer windows.ReleaseMutex(handle)
			return fn()
		case uint32(windows.WAIT_TIMEOUT):
			continue
		default:
			if waitErr != nil {
				return waitErr
			}
			return fmt.Errorf("unexpected wait status %d", status)
		}
	}
}
