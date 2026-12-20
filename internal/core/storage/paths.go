package storage

import (
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/core/brand"
	"switchacc/internal/platform/paths"
)

// ResolveAppDataDir returns the standard per-OS application data directory:
//   - Env override: SWITCHACC_DATA_DIR / TCS_DATA_DIR / AS_DATA_DIR
//   - Windows: %APPDATA%\switchacc
//   - macOS:   ~/Library/Application Support/switchacc
//   - Linux:   $XDG_CONFIG_HOME/switchacc (or ~/.config/switchacc)
func ResolveAppDataDir() string {
	if envDir := strings.TrimSpace(os.Getenv("SWITCHACC_DATA_DIR")); envDir != "" {
		return paths.CleanAbs(envDir)
	}
	if dataDir := brand.GetenvWithLegacy("TCS_DATA_DIR", "AS_DATA_DIR"); dataDir != "" {
		return paths.CleanAbs(dataDir)
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return paths.CleanAbs(filepath.Join(strings.TrimSpace(cfgDir), "switchacc"))
	}
	if installRoot := paths.InstallRootDir(); installRoot != "" {
		return paths.CleanAbs(installRoot)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return paths.CleanAbs(filepath.Join(strings.TrimSpace(home), ".switchacc"))
	}
	return paths.CleanAbs("switchacc_data")
}

// ResolveLogsDir returns the standard per-OS logs and UI state directory (<AppDataDir>/logs).
func ResolveLogsDir() string {
	return filepath.Join(ResolveAppDataDir(), "logs")
}

// ResolveRootStoreDir resolves the root accounts_store directory under the standard per-OS AppDataDir.
func ResolveRootStoreDir(_, _ string) string {
	return filepath.Join(ResolveAppDataDir(), "accounts_store")
}

// ResolveEngineStoreDir resolves the store directory for a specific engine ("antigravity" or "codex").
func ResolveEngineStoreDir(override, engine, workDir, exePath string) string {
	if strings.TrimSpace(override) != "" {
		return paths.CleanAbs(override)
	}
	root := ResolveRootStoreDir(workDir, exePath)
	if root == "" {
		return ""
	}
	return filepath.Join(root, engine)
}

// ResolveCodexStoreDir resolves the Codex engine store directory (<AppDataDir>/accounts_store/codex).
func ResolveCodexStoreDir(override, workDir, exePath string) string {
	return ResolveEngineStoreDir(override, "codex", workDir, exePath)
}

// ResolveDataRootDir derives the parent data root directory from an engine or accounts_store path.
func ResolveDataRootDir(storeDir string) string {
	if strings.TrimSpace(storeDir) == "" {
		return ResolveAppDataDir()
	}
	clean := filepath.Clean(storeDir)
	base := filepath.Base(clean)
	if strings.EqualFold(base, "antigravity") || strings.EqualFold(base, "codex") {
		parent := filepath.Dir(clean)
		if strings.EqualFold(filepath.Base(parent), "accounts_store") {
			return filepath.Dir(parent)
		}
	}
	if strings.EqualFold(base, "accounts_store") {
		return filepath.Dir(clean)
	}
	return filepath.Dir(clean)
}
