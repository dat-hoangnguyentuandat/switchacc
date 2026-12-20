// Reconstructed from switchacc.exe (.text 0x140b93420..0x140b93e40)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"switchacc/internal/core/brand"
	"switchacc/internal/core/storage"
)

const defaultMaxLogBytes = 1 << 20

type updaterLogger struct {
	mu       sync.Mutex
	logPath  string
	maxBytes int64
}

func resolveLogDirWithTesting(cfg Config, mode InstallMode, installRoot string, isDevRepo, isTesting bool) string {
	if cfg.DisableFileLog {
		return ""
	}
	if strings.TrimSpace(cfg.LogDir) != "" {
		return cleanAbsPath(cfg.LogDir)
	}
	if isTesting || isDevRepo {
		return ""
	}
	if brand.GetenvWithLegacy("TCS_DATA_DIR", "AS_DATA_DIR") != "" {
		root := storage.ResolveDataRootDir(storage.ResolveRootStoreDir("", cleanAbsPath(cfg.ExecutablePath)))
		if root == "" {
			return ""
		}
		return filepath.Join(root, "logs")
	}
	if mode == InstallModeMSI && strings.TrimSpace(installRoot) != "" {
		return filepath.Join(cleanAbsPath(installRoot), "logs")
	}
	if cfg.ExecutablePath == "" {
		return ""
	}
	root := storage.ResolveDataRootDir(storage.ResolveRootStoreDir("", cleanAbsPath(cfg.ExecutablePath)))
	if root == "" {
		return ""
	}
	return filepath.Join(root, "logs")
}

func newUpdaterLogger(cfg Config, mode InstallMode, installRoot string, isDevRepo bool) *updaterLogger {
	dir := resolveLogDirWithTesting(cfg, mode, installRoot, isDevRepo, testing.Testing())
	if dir == "" {
		return &updaterLogger{}
	}
	return &updaterLogger{
		logPath:  filepath.Join(dir, "updater.log"),
		maxBytes: defaultMaxLogBytes,
	}
}

func sanitizeSingleLineLog(msg string) string {
	s := strings.ReplaceAll(msg, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func (l *updaterLogger) Logf(level, format string, args ...any) {
	if l == nil || l.logPath == "" {
		return
	}
	msg := sanitizeSingleLineLog(fmt.Sprintf(format, args...))
	lvl := strings.ToUpper(strings.TrimSpace(level))
	if lvl == "" {
		lvl = "INFO"
	}
	line := fmt.Sprintf("%s [%s] %s\n", time.Now().UTC().Format(time.RFC3339Nano), lvl, msg)

	l.mu.Lock()
	defer l.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(l.logPath), 0o755); err != nil {
		return
	}
	maxBytes := l.maxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxLogBytes
	}
	if info, err := os.Stat(l.logPath); err == nil && info.Size() > 0 && info.Size()+int64(len(line)) > maxBytes {
		backup := l.logPath + ".1"
		_ = os.Remove(backup)
		_ = os.Rename(l.logPath, backup)
	}
	f, err := os.OpenFile(l.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write([]byte(line))
	_ = f.Close()
}
