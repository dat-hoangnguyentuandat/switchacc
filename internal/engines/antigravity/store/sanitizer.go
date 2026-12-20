package store

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"switchacc/internal/core/storage"
)

const envStoreDir = "ANTIGRAVITY_STORE_DIR"

var (
	invalidFilenameCharsRe = regexp.MustCompile(`[^a-z0-9_.@+-]`)
	multiDotRe             = regexp.MustCompile(`\.{2,}`)
	windowsReservedNames   = map[string]struct{}{
		"con": {}, "prn": {}, "aux": {}, "nul": {},
		"com1": {}, "com2": {}, "com3": {}, "com4": {}, "com5": {}, "com6": {}, "com7": {}, "com8": {}, "com9": {},
		"lpt1": {}, "lpt2": {}, "lpt3": {}, "lpt4": {}, "lpt5": {}, "lpt6": {}, "lpt7": {}, "lpt8": {}, "lpt9": {},
	}
)

// SanitizeFilename converts an email or identifier into a safe filename stem.
func SanitizeFilename(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = invalidFilenameCharsRe.ReplaceAllString(s, "_")
	s = multiDotRe.ReplaceAllString(s, ".")
	s = strings.Trim(s, "._ ")
	s = strings.ReplaceAll(s, string(filepath.Separator), "_")
	s = filepath.Base(s)
	if s == "" || s == "." || s == ".." {
		s = "account"
	}
	if _, reserved := windowsReservedNames[s]; reserved {
		s = "_" + s
	}
	return s
}

// SafeAccountPath resolves email to a JSON file strictly inside baseDir.
func SafeAccountPath(baseDir, email string) (string, error) {
	trimmedBase := strings.TrimSpace(baseDir)
	if trimmedBase == "" {
		return "", fmt.Errorf("store directory is empty")
	}
	absBase, err := filepath.Abs(trimmedBase)
	if err != nil {
		return "", fmt.Errorf("failed resolving store directory: %w", err)
	}
	stem := SanitizeFilename(email)
	candidate := filepath.Join(absBase, stem+".json")
	rel, err := filepath.Rel(absBase, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes root store: %s", candidate)
	}
	return candidate, nil
}

// GetDefaultStoreDir returns the default Antigravity engine account store directory.
func GetDefaultStoreDir() string {
	wd, _ := os.Getwd()
	exe, _ := os.Executable()
	return storage.ResolveEngineStoreDir(os.Getenv(envStoreDir), "antigravity", wd, exe)
}

// GetDefaultRootStoreDir returns the default root accounts store directory.
func GetDefaultRootStoreDir() string {
	if override := strings.TrimSpace(os.Getenv(envStoreDir)); override != "" {
		return override
	}
	wd, _ := os.Getwd()
	exe, _ := os.Executable()
	return storage.ResolveRootStoreDir(wd, exe)
}
