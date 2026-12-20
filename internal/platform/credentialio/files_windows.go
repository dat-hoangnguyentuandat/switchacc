//go:build windows

package credentialio

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

var removeRetryDelays = []time.Duration{
	50 * time.Millisecond,
	100 * time.Millisecond,
	200 * time.Millisecond,
	400 * time.Millisecond,
	600 * time.Millisecond,
	800 * time.Millisecond,
}

// CheckPath verifies that neither path nor any existing ancestor is a Windows reparse point.
func CheckPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	cur := abs
	for {
		ptr, err := windows.UTF16PtrFromString(cur)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if err == nil {
			if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return errors.New("credential path contains a reparse point")
			}
		} else if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil
		}
		cur = parent
	}
}

// Protect restricts the DACL on path to full access for the current process user only.
func Protect(path string, isDir bool) error {
	if err := CheckPath(path); err != nil {
		return err
	}
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sid := tu.User.Sid.String()
	inherit := ""
	if isDir {
		inherit = "OICI"
	}
	sddl := "D:P(A;" + inherit + ";FA;;;" + sid + ")"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

// PrivateDir creates dir (if needed) and applies a user-only protected DACL.
func PrivateDir(dir string) error {
	if err := CheckPath(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return Protect(dir, true)
}

// Read validates path is a regular file with no reparse point ancestors and reads its contents.
func Read(path string) ([]byte, error) {
	if err := CheckPath(path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("credential is not a regular file")
	}
	return os.ReadFile(path)
}

// Write atomically writes data to path with a user-only protected DACL.
func Write(path string, data []byte) error {
	if err := CheckPath(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "credential_*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	defer tmp.Close()

	if err := Protect(tmpName, false); err != nil {
		return err
	}
	n, err := tmp.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := CheckPath(path); err != nil {
		return err
	}
	srcPtr, err := windows.UTF16PtrFromString(tmpName)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(srcPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.PathError{Op: "replace", Path: path, Err: err}
	}
	return nil
}

// AtomicCopyFile streams src into a protected temp file in dst's directory and replaces dst atomically.
func AtomicCopyFile(ctx context.Context, src, dst string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckPath(dst); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("source path is a directory")
	}

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "stage_*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed := false
	moved := false
	defer func() {
		if !closed && tmp != nil {
			_ = tmp.Close()
		}
		if !moved {
			_ = os.Remove(tmpName)
		}
	}()

	if err := Protect(tmpName, false); err != nil {
		return err
	}

	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := in.Read(buf)
		if n > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			wn, writeErr := tmp.Write(buf[:n])
			if writeErr != nil {
				return writeErr
			}
			if wn != n {
				return io.ErrShortWrite
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return readErr
		}
	}

	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	closed = true

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := CheckPath(dst); err != nil {
		return err
	}
	srcPtr, err := windows.UTF16PtrFromString(tmpName)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(srcPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.PathError{Op: "replace", Path: dst, Err: err}
	}
	moved = true
	return nil
}

// RemoveAll recursively removes path using Windows extended-length paths and transient error retries.
func RemoveAll(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("empty removal path")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if filepath.Dir(abs) == abs {
		return errors.New("refusing to remove filesystem root")
	}
	if err := CheckPath(abs); err != nil {
		return err
	}
	extPath := toWindowsExtendedPath(abs)
	ptr, err := windows.UTF16PtrFromString(extPath)
	if err != nil {
		return err
	}
	if _, err := windows.GetFileAttributes(ptr); err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
	}

	var lastErr error
	for attempt := 0; attempt <= len(removeRetryDelays); attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		lastErr = removeNodeWindows(extPath)
		if lastErr == nil {
			return nil
		}
		if !isTransientRemoveErr(lastErr) || attempt == len(removeRetryDelays) {
			return lastErr
		}
		timer := time.NewTimer(removeRetryDelays[attempt])
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
	return lastErr
}

func toWindowsExtendedPath(path string) string {
	if strings.HasPrefix(path, `\\?\`) {
		return path
	}
	cleaned := filepath.Clean(path)
	if strings.HasPrefix(cleaned, `\\`) {
		return `\\?\UNC\` + cleaned[2:]
	}
	return `\\?\` + cleaned
}

func removeNodeWindows(extPath string) error {
	ptr, err := windows.UTF16PtrFromString(extPath)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
		return &os.PathError{Op: "stat", Path: extPath, Err: err}
	}

	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
			if err := windows.RemoveDirectory(ptr); err != nil &&
				!errors.Is(err, windows.ERROR_FILE_NOT_FOUND) &&
				!errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
				return &os.PathError{Op: "remove", Path: extPath, Err: err}
			}
			return nil
		}
		if err := windows.DeleteFile(ptr); err != nil &&
			!errors.Is(err, windows.ERROR_FILE_NOT_FOUND) &&
			!errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return &os.PathError{Op: "remove", Path: extPath, Err: err}
		}
		return nil
	}

	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		if attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
			newAttrs := attrs &^ windows.FILE_ATTRIBUTE_READONLY
			if newAttrs == 0 {
				newAttrs = windows.FILE_ATTRIBUTE_NORMAL
			}
			_ = windows.SetFileAttributes(ptr, newAttrs)
		}
		if err := windows.DeleteFile(ptr); err != nil &&
			!errors.Is(err, windows.ERROR_FILE_NOT_FOUND) &&
			!errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return &os.PathError{Op: "remove", Path: extPath, Err: err}
		}
		return nil
	}

	if attrs&windows.FILE_ATTRIBUTE_READONLY != 0 {
		newAttrs := attrs &^ windows.FILE_ATTRIBUTE_READONLY
		if newAttrs == 0 {
			newAttrs = windows.FILE_ATTRIBUTE_NORMAL
		}
		_ = windows.SetFileAttributes(ptr, newAttrs)
	}

	entries, err := os.ReadDir(extPath)
	if err != nil {
		if os.IsNotExist(err) ||
			errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
			errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
		return err
	}

	base := strings.TrimRight(extPath, `\`)
	var firstErr error
	for _, entry := range entries {
		if err := removeNodeWindows(base + `\` + entry.Name()); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if err := windows.RemoveDirectory(ptr); err != nil &&
		!errors.Is(err, windows.ERROR_FILE_NOT_FOUND) &&
		!errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		if firstErr != nil {
			return firstErr
		}
		return &os.PathError{Op: "remove", Path: extPath, Err: err}
	}
	return firstErr
}

func isTransientRemoveErr(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_DIR_NOT_EMPTY) ||
		errors.Is(err, windows.ERROR_DELETE_PENDING) ||
		errors.Is(err, os.ErrPermission)
}
