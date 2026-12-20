package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/platform/credentialio"
)

type migrationMove struct {
	src string
	dst string
}

// ValidateLegacyAccountFile validates a single legacy root-level account JSON file before migration.
func ValidateLegacyAccountFile(rootDir, filePath string) (*StoredAccountEnvelope, error) {
	cleanRoot := filepath.Clean(rootDir)
	cleanFile := filepath.Clean(filePath)
	rel, err := filepath.Rel(cleanRoot, cleanFile)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.Dir(cleanFile) != cleanRoot {
		return nil, fmt.Errorf("legacy file %s is outside root store %s", filePath, rootDir)
	}
	info, err := os.Lstat(cleanFile)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("legacy file %s is not a regular file", filePath)
	}
	raw, err := os.ReadFile(cleanFile)
	if err != nil {
		return nil, err
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if strings.TrimSpace(env.Email) == "" || env.TokenData == nil || !env.TokenData.IsValid() {
		return nil, fmt.Errorf("legacy file %s does not contain a valid Antigravity account", filePath)
	}
	return &env, nil
}

// MigrateLegacyRootStore moves valid legacy root-level Antigravity account JSON files into rootDir/antigravity.
func MigrateLegacyRootStore(rootDir string) (int, error) {
	trimmed := strings.TrimSpace(rootDir)
	if trimmed == "" {
		return 0, fmt.Errorf("root store directory is empty")
	}
	if err := credentialio.CheckPath(trimmed); err != nil {
		return 0, err
	}
	targetDir := filepath.Join(trimmed, "antigravity")
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}

	var moves []migrationMove
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			continue
		}
		src := filepath.Join(trimmed, name)
		if _, verr := ValidateLegacyAccountFile(trimmed, src); verr != nil {
			continue
		}
		dst := filepath.Join(targetDir, name)
		if _, serr := os.Stat(dst); serr == nil {
			continue
		}
		moves = append(moves, migrationMove{src: src, dst: dst})
	}

	moved := 0
	for _, m := range moves {
		if err := os.Rename(m.src, m.dst); err != nil {
			return moved, fmt.Errorf("migration move %s -> %s failed: %w", m.src, m.dst, err)
		}
		moved++
	}
	return moved, nil
}

// MigrateLegacyDiscoveredStore migrates legacy discovered account JSON files into dataRoot/discovered_accounts.
func MigrateLegacyDiscoveredStore(storeDir string) (int, error) {
	trimmed := strings.TrimSpace(storeDir)
	if trimmed == "" {
		return 0, nil
	}
	legacyDir := filepath.Join(trimmed, "discovered_accounts")
	if _, err := os.Stat(legacyDir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	targetDir := filepath.Join(filepath.Dir(trimmed), "discovered_accounts")
	if filepath.Clean(legacyDir) == filepath.Clean(targetDir) {
		return 0, nil
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(legacyDir)
	if err != nil {
		return 0, err
	}
	moved := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		src := filepath.Join(legacyDir, entry.Name())
		dst := filepath.Join(targetDir, entry.Name())
		if _, serr := os.Stat(dst); serr == nil {
			continue
		}
		raw, rerr := os.ReadFile(src)
		if rerr != nil {
			continue
		}
		var env DiscoveredAccountEnvelope
		if uerr := json.Unmarshal(raw, &env); uerr != nil || strings.TrimSpace(env.Email) == "" {
			continue
		}
		if err := os.Rename(src, dst); err == nil {
			moved++
		}
	}
	return moved, nil
}
