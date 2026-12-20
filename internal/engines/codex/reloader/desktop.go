package reloader

import (
	"os"
	"path/filepath"
	"strings"
)

func ResolveDefaultCodexAuthPath() string {
	if home := strings.TrimSpace(os.Getenv("CODEX_HOME")); home != "" {
		return filepath.Clean(filepath.Join(home, "auth.json"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Clean(filepath.Join(home, ".codex", "auth.json"))
	}
	if prof := strings.TrimSpace(os.Getenv("USERPROFILE")); prof != "" {
		return filepath.Clean(filepath.Join(prof, ".codex", "auth.json"))
	}
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
		return filepath.Clean(filepath.Join(home, ".codex", "auth.json"))
	}
	return ""
}
