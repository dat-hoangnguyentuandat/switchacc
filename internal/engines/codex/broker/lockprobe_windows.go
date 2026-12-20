//go:build windows

package broker

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// IsThreadWriterLocked probes whether Codex holds an exclusive writer lock for threadID.
func IsThreadWriterLocked(codexHome, threadID string) bool {
	codexHome = strings.TrimSpace(codexHome)
	threadID = strings.TrimSpace(threadID)
	if codexHome == "" || threadID == "" {
		return false
	}
	if strings.ContainsAny(threadID, `/\:`) || strings.Contains(threadID, "..") {
		return false
	}

	lockPath := filepath.Join(codexHome, "thread-writer-locks", threadID+".lock")
	ptr, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return false
	}

	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
	}
	_ = windows.CloseHandle(h)
	return false
}
