//go:build windows

// Reconstructed from Uninstall.exe (.text 0x1401a91c0..0x1401ab320)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package installstate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"switchacc/internal/platform/fileupdate"

	"golang.org/x/sys/windows"
)

const (
	engineBinaryName       = "ceo-kit.exe"
	legacyEngineBinaryName = "ceo-plugin.exe"
)

func evalExistingAncestor(path string) string {
	cur := filepath.Clean(path)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(path)
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

func lockIdentity(installRoot string) (string, error) {
	trimmed := strings.TrimSpace(installRoot)
	if trimmed == "" {
		return "", fmt.Errorf("empty installation root")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	canon := evalExistingAncestor(abs)
	return "installation:" + strings.ToLower(canon), nil
}

// WithInstallation serializes lifecycle mutations for an installation root.
func WithInstallation(ctx context.Context, installRoot string, fn func() error) error {
	id, err := lockIdentity(installRoot)
	if err != nil {
		return err
	}
	return fileupdate.WithLock(ctx, id, fn)
}

func isEngineProcessPrefix(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(lower, strings.ToLower(engineBinaryName)) {
		return true
	}
	legacyBase := strings.ToLower("ceo-plugin") + ".exe"
	return strings.HasPrefix(lower, legacyBase)
}

func isEngineProcessName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	primary := strings.ToLower(engineBinaryName)
	legacy := strings.ToLower("ceo-plugin") + ".exe"
	if lower == primary || lower == legacy {
		return true
	}
	if strings.HasPrefix(lower, primary+".") && strings.HasSuffix(lower, ".old") {
		return true
	}
	if strings.HasPrefix(lower, legacy+".") && strings.HasSuffix(lower, ".old") {
		return true
	}
	return false
}

func isRetiredEngineFileName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	primary := strings.ToLower(engineBinaryName)
	legacy := strings.ToLower("ceo-plugin") + ".exe"
	if strings.HasPrefix(lower, primary+".") && strings.HasSuffix(lower, ".old") {
		return true
	}
	if strings.HasPrefix(lower, legacy+".") && strings.HasSuffix(lower, ".old") {
		return true
	}
	return false
}

func queryProcessImageName(pid uint32) (string, bool, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("cannot identify running engine PID %d: %w", pid, err)
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		if status, _ := windows.WaitForSingleObject(h, 0); status == windows.WAIT_OBJECT_0 {
			return "", false, nil
		}
		return "", false, fmt.Errorf("query engine PID %d: %w", pid, err)
	}
	return syscall.UTF16ToString(buf[:size]), true, nil
}

func isSpecificImageRunning(imagePath string) (bool, error) {
	cleanTarget := filepath.Clean(imagePath)
	targetInfo, targetStatErr := os.Stat(cleanTarget)

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return false, err
	}
	selfPID := uint32(os.Getpid())
	for {
		if entry.ProcessID != selfPID {
			exeName := syscall.UTF16ToString(entry.ExeFile[:])
			if isEngineProcessPrefix(exeName) {
				img, alive, qErr := queryProcessImageName(entry.ProcessID)
				if qErr != nil {
					return false, qErr
				}
				if alive {
					cleanImg := filepath.Clean(img)
					if strings.EqualFold(cleanImg, cleanTarget) {
						return true, nil
					}
					if targetStatErr == nil {
						if imgInfo, err := os.Stat(cleanImg); err == nil && os.SameFile(targetInfo, imgInfo) {
							return true, nil
						}
					}
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return false, nil
}

// PruneRetiredEngines removes previously retired .old engine binaries in binDir.
func PruneRetiredEngines(binDir string) {
	dir := strings.TrimSpace(binDir)
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if isRetiredEngineFileName(entry.Name()) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// RetireEngineBinary renames a running engine binary to a .old sibling and copies it back if needed.
func RetireEngineBinary(binDir, binaryName string) error {
	return retireEngineBinary(binDir, binaryName)
}

func retireEngineBinary(binDir, binaryName string) error {
	dir := strings.TrimSpace(binDir)
	name := strings.TrimSpace(binaryName)
	if dir == "" || name == "" {
		return nil
	}
	PruneRetiredEngines(dir)

	target := filepath.Join(dir, name)
	if _, err := os.Stat(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	running, err := isSpecificImageRunning(target)
	if err != nil {
		return err
	}
	if !running {
		return nil
	}

	retiredName := fmt.Sprintf("%s.%d.old", name, time.Now().UnixNano())
	retiredPath := filepath.Join(dir, retiredName)

	srcPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(retiredPath)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(srcPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING); err != nil {
		return fmt.Errorf("move running engine to %s: %w", retiredPath, err)
	}

	data, err := os.ReadFile(retiredPath)
	if err != nil {
		_ = windows.MoveFileEx(dstPtr, srcPtr, windows.MOVEFILE_REPLACE_EXISTING)
		return fmt.Errorf("read retired engine %s: %w", retiredPath, err)
	}
	if err := os.WriteFile(target, data, 0o755); err != nil {
		_ = windows.MoveFileEx(dstPtr, srcPtr, windows.MOVEFILE_REPLACE_EXISTING)
		return fmt.Errorf("copy back engine to %s: %w", target, err)
	}
	return nil
}

// NoRunningEngine verifies no engine binary inside binDir is currently running.
func NoRunningEngine(binDir string) error {
	dir := strings.TrimSpace(binDir)
	if dir == "" {
		return nil
	}
	cleanDir := filepath.Clean(dir)
	dirInfo, dirStatErr := os.Stat(cleanDir)

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return err
	}
	selfPID := uint32(os.Getpid())
	for {
		if entry.ProcessID != selfPID {
			exeName := syscall.UTF16ToString(entry.ExeFile[:])
			if isEngineProcessPrefix(exeName) {
				img, alive, qErr := queryProcessImageName(entry.ProcessID)
				if qErr != nil {
					return qErr
				}
				if alive {
					cleanImg := filepath.Clean(img)
					base := filepath.Base(cleanImg)
					if isEngineProcessName(base) {
						imgDir := filepath.Dir(cleanImg)
						if strings.EqualFold(imgDir, cleanDir) {
							return fmt.Errorf("engine PID %d is running; close its MCP connection and retry", entry.ProcessID)
						}
						if dirStatErr == nil {
							if imgDirInfo, err := os.Stat(imgDir); err == nil && os.SameFile(dirInfo, imgDirInfo) {
								return fmt.Errorf("engine PID %d is running; close its MCP connection and retry", entry.ProcessID)
							}
						}
						if imgInfo, err := os.Stat(cleanImg); err == nil {
							if candidateInfo, err := os.Stat(filepath.Join(cleanDir, base)); err == nil && os.SameFile(imgInfo, candidateInfo) {
								return fmt.Errorf("engine PID %d is running; close its MCP connection and retry", entry.ProcessID)
							}
						}
					}
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return nil
}
