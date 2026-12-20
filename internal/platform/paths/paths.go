package paths

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var testMode = "0"

// CleanAbs trims whitespace and returns the absolute path, falling back to filepath.Clean on error.
func CleanAbs(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return abs
}

// AntigravityCLIDataDir returns the Antigravity CLI data directory.
func AntigravityCLIDataDir() string {
	if override := strings.TrimSpace(os.Getenv("ANTIGRAVITY_CLI_DATA_DIR")); override != "" {
		return CleanAbs(override)
	}
	if testMode == "1" {
		return CleanAbs(filepath.Join(os.TempDir(), "switchacc-test-antigravity-cli"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return CleanAbs(filepath.Join(strings.TrimSpace(home), ".gemini", "antigravity-cli"))
	}
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
		return CleanAbs(filepath.Join(home, ".gemini", "antigravity-cli"))
	}
	if home := strings.TrimSpace(os.Getenv("USERPROFILE")); home != "" {
		return CleanAbs(filepath.Join(home, ".gemini", "antigravity-cli"))
	}
	return ""
}

// DesktopDir returns the current user's desktop directory.
func DesktopDir() string {
	home, _ := os.UserHomeDir()
	return DesktopDirForHome(home)
}

type datedFile struct {
	path    string
	modTime time.Time
}

func sortExistingFilesNewestFirst(paths []string) []string {
	entries := make([]datedFile, 0, len(paths))
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		abs := CleanAbs(p)
		if abs == "" {
			continue
		}
		entries = append(entries, datedFile{
			path:    abs,
			modTime: info.ModTime(),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].modTime.Equal(entries[j].modTime) {
			return entries[i].path < entries[j].path
		}
		return entries[i].modTime.After(entries[j].modTime)
	})
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.path
	}
	return out
}

func sortedGlobFiles(pattern string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}
	return sortExistingFilesNewestFirst(matches)
}
