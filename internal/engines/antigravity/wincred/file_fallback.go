package wincred

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/platform/paths"
)

const (
	envStandaloneTokenFile  = "ANTIGRAVITY_STANDALONE_TOKEN_FILE"
	envCLITokenFile         = "ANTIGRAVITY_CLI_TOKEN_FILE"
	envUnifiedSessionFlag   = "ANTIGRAVITY_UNIFIED_SESSION_FLAG_FILE"
	envSessionLiveQA        = "ANTIGRAVITY_SESSION_LIVE_QA"
	unifiedTokenSuffix      = "-unified"
	unifiedFlagSuffix       = "-unified-session"
	defaultStandaloneFile   = "jetski-standalone-oauth-token"
	defaultCLITokenFile     = "antigravity-oauth-token"
	defaultUnifiedFlagFile  = "antigravity-unified-session"
	liveQATestGeminiDirName = "switchacc-test-gemini"
)

var (
	filePathOverrideMu      sync.RWMutex
	standalonePathOverride  string
	cliTokenPathOverride    string
	unifiedFlagPathOverride string
)

func hasExplicitCLITokenPathOverride() bool {
	filePathOverrideMu.RLock()
	ov := strings.TrimSpace(cliTokenPathOverride)
	filePathOverrideMu.RUnlock()
	if ov != "" {
		return true
	}
	return strings.TrimSpace(os.Getenv(envCLITokenFile)) != ""
}

// DefaultFileTokenPath returns the standalone file-fallback token path.
func DefaultFileTokenPath() string {
	filePathOverrideMu.RLock()
	ov := strings.TrimSpace(standalonePathOverride)
	filePathOverrideMu.RUnlock()
	if ov != "" {
		return ov
	}
	if envPath := strings.TrimSpace(os.Getenv(envStandaloneTokenFile)); envPath != "" {
		return envPath
	}
	if strings.TrimSpace(os.Getenv(envSessionLiveQA)) != "" {
		return filepath.Join(os.TempDir(), liveQATestGeminiDirName, defaultStandaloneFile)
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", defaultStandaloneFile)
}

// DefaultCLIFileTokenPath returns the Antigravity CLI file-fallback token path.
func DefaultCLIFileTokenPath() string {
	filePathOverrideMu.RLock()
	ov := strings.TrimSpace(cliTokenPathOverride)
	filePathOverrideMu.RUnlock()
	if ov != "" {
		return ov
	}
	if envPath := strings.TrimSpace(os.Getenv(envCLITokenFile)); envPath != "" {
		return envPath
	}
	cliDir := strings.TrimSpace(paths.AntigravityCLIDataDir())
	if cliDir == "" {
		return ""
	}
	return filepath.Join(cliDir, defaultCLITokenFile)
}

// DefaultUnifiedSessionFlagPath returns the keyring unified-session flag file path.
func DefaultUnifiedSessionFlagPath() string {
	filePathOverrideMu.RLock()
	ov := strings.TrimSpace(unifiedFlagPathOverride)
	filePathOverrideMu.RUnlock()
	if ov != "" {
		return ov
	}
	if envPath := strings.TrimSpace(os.Getenv(envUnifiedSessionFlag)); envPath != "" {
		return envPath
	}
	base := DefaultFileTokenPath()
	if base == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(base), defaultUnifiedFlagFile)
}

func flagFileExists(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	info, err := os.Stat(trimmed)
	return err == nil && !info.IsDir()
}

// IsUnifiedKeyringFlagActive reports whether the unified keyring session flag file exists.
func IsUnifiedKeyringFlagActive() bool {
	return flagFileExists(DefaultUnifiedSessionFlagPath())
}

// IsUnifiedFileFallbackFlagActive reports whether the standalone file-fallback unified flag exists.
func IsUnifiedFileFallbackFlagActive() bool {
	base := DefaultFileTokenPath()
	if base == "" {
		return false
	}
	return flagFileExists(base + unifiedFlagSuffix)
}

// IsUnifiedCLIFallbackFlagActive reports whether the CLI file-fallback unified flag exists.
func IsUnifiedCLIFallbackFlagActive() bool {
	base := DefaultCLIFileTokenPath()
	if base == "" {
		return false
	}
	return flagFileExists(base + unifiedFlagSuffix)
}

// IsUnifiedSessionActive reports whether any unified session flag file is active.
func IsUnifiedSessionActive() bool {
	return IsUnifiedKeyringFlagActive() || IsUnifiedFileFallbackFlagActive() || IsUnifiedCLIFallbackFlagActive()
}

func readTokenFileAt(path string) (*model.TokenData, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, ErrNotFound
	}
	data, err := os.ReadFile(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, ErrInvalidPayload
	}
	var tok model.TokenData
	if err := json.Unmarshal(data, &tok); err != nil {
		return nil, err
	}
	if !tok.IsValid() {
		return nil, ErrInvalidPayload
	}
	return &tok, nil
}

func writeTokenFileAt(path, tmpPattern string, token *model.TokenData) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("file fallback token path unavailable")
	}
	if token == nil || !token.IsValid() {
		return ErrInvalidPayload
	}
	payload, err := json.Marshal(token)
	if err != nil {
		return err
	}
	dir := filepath.Dir(trimmed)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed creating token directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, tmpPattern)
	if err != nil {
		return fmt.Errorf("failed creating temp token file: %w", err)
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(payload); err != nil {
		return fmt.Errorf("failed writing temp token file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("failed syncing temp token file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed closing temp token file: %w", err)
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpPath, trimmed)
		if renameErr == nil {
			success = true
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
	}
	return fmt.Errorf("failed moving temp token file to %s: %w", trimmed, renameErr)
}

func deleteTokenFileAt(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	if err := os.Remove(trimmed); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ReadFileFallbackToken reads the standalone file-fallback token.
func ReadFileFallbackToken() (*model.TokenData, error) {
	return readTokenFileAt(DefaultFileTokenPath())
}

// ReadUnifiedFileFallbackToken reads the standalone unified file-fallback token.
func ReadUnifiedFileFallbackToken() (*model.TokenData, error) {
	base := DefaultFileTokenPath()
	if base == "" {
		return nil, ErrNotFound
	}
	return readTokenFileAt(base + unifiedTokenSuffix)
}

// ReadCLIFileFallbackToken reads the CLI file-fallback token.
func ReadCLIFileFallbackToken() (*model.TokenData, error) {
	return readTokenFileAt(DefaultCLIFileTokenPath())
}

// ReadUnifiedCLIFileFallbackToken reads the CLI unified file-fallback token.
func ReadUnifiedCLIFileFallbackToken() (*model.TokenData, error) {
	base := DefaultCLIFileTokenPath()
	if base == "" {
		return nil, ErrNotFound
	}
	return readTokenFileAt(base + unifiedTokenSuffix)
}

// WriteFileFallbackToken writes the standalone file-fallback token.
func WriteFileFallbackToken(token *model.TokenData) error {
	return writeTokenFileAt(DefaultFileTokenPath(), "jetski-oauth-tmp-*", token)
}

// WriteUnifiedFileFallbackToken writes the standalone unified file-fallback token.
func WriteUnifiedFileFallbackToken(token *model.TokenData) error {
	base := DefaultFileTokenPath()
	if base == "" {
		return errors.New("file fallback token path unavailable")
	}
	return writeTokenFileAt(base+unifiedTokenSuffix, "jetski-oauth-unified-tmp-*", token)
}

// WriteCLIFileFallbackToken writes the CLI file-fallback token.
func WriteCLIFileFallbackToken(token *model.TokenData) error {
	return writeTokenFileAt(DefaultCLIFileTokenPath(), "agy-oauth-tmp-*", token)
}

// WriteUnifiedCLIFileFallbackToken writes the CLI unified file-fallback token.
func WriteUnifiedCLIFileFallbackToken(token *model.TokenData) error {
	base := DefaultCLIFileTokenPath()
	if base == "" {
		return errors.New("cli file fallback token path unavailable")
	}
	return writeTokenFileAt(base+unifiedTokenSuffix, "agy-oauth-unified-tmp-*", token)
}

// DeleteFileFallbackToken deletes the standalone file-fallback token.
func DeleteFileFallbackToken() error {
	return deleteTokenFileAt(DefaultFileTokenPath())
}

// DeleteUnifiedFileFallbackToken deletes the standalone unified file-fallback token.
func DeleteUnifiedFileFallbackToken() error {
	base := DefaultFileTokenPath()
	if base == "" {
		return nil
	}
	return deleteTokenFileAt(base + unifiedTokenSuffix)
}

// DeleteCLIFileFallbackToken deletes the CLI file-fallback token.
func DeleteCLIFileFallbackToken() error {
	return deleteTokenFileAt(DefaultCLIFileTokenPath())
}

// DeleteUnifiedCLIFileFallbackToken deletes the CLI unified file-fallback token.
func DeleteUnifiedCLIFileFallbackToken() error {
	base := DefaultCLIFileTokenPath()
	if base == "" {
		return nil
	}
	return deleteTokenFileAt(base + unifiedTokenSuffix)
}

// WriteUnifiedFlagFileAt atomically creates a unified-session marker file at path.
func WriteUnifiedFlagFileAt(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("unified session flag path unavailable")
	}
	dir := filepath.Dir(trimmed)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed creating unified session flag directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "unified-flag-tmp-*")
	if err != nil {
		return fmt.Errorf("failed creating temp unified session flag file: %w", err)
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write([]byte("1\n")); err != nil {
		return fmt.Errorf("failed writing temp unified session flag file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("failed syncing temp unified session flag file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed closing temp unified session flag file: %w", err)
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpPath, trimmed)
		if renameErr == nil {
			success = true
			return nil
		}
		time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
	}
	return fmt.Errorf("failed moving temp unified session flag file to %s: %w", trimmed, renameErr)
}

// DeleteUnifiedFlagFileAt removes a unified-session marker file if present.
func DeleteUnifiedFlagFileAt(path string) error {
	return deleteTokenFileAt(strings.TrimSpace(path))
}

// DeleteAllUnifiedSessionFlags removes all unified-session marker files.
func DeleteAllUnifiedSessionFlags() error {
	var firstErr error
	pathsToDelete := []string{DefaultUnifiedSessionFlagPath()}
	if base := DefaultFileTokenPath(); base != "" {
		pathsToDelete = append(pathsToDelete, base+unifiedFlagSuffix)
	}
	if cliBase := DefaultCLIFileTokenPath(); cliBase != "" {
		pathsToDelete = append(pathsToDelete, cliBase+unifiedFlagSuffix)
	}
	for _, p := range pathsToDelete {
		if err := DeleteUnifiedFlagFileAt(p); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
