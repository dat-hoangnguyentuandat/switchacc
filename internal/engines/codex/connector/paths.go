package connector

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/engines/codex/model"
)

func ResolveDesktopPaths(overrideCodexHome string) (model.DesktopPaths, error) {
	home := strings.TrimSpace(overrideCodexHome)
	if home == "" {
		home = strings.TrimSpace(os.Getenv("CODEX_HOME"))
	}
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return model.DesktopPaths{}, fmt.Errorf("get user home dir: %w", err)
		}
		home = filepath.Join(userHome, ".codex")
	}
	absHome, err := filepath.Abs(home)
	if err != nil {
		return model.DesktopPaths{}, err
	}

	resolveDB := func(name string) string {
		direct := filepath.Join(absHome, name)
		if _, err := os.Stat(direct); err == nil {
			return direct
		}
		nested := filepath.Join(absHome, "sqlite", name)
		if _, err := os.Stat(nested); err == nil {
			return nested
		}
		return direct
	}

	return model.DesktopPaths{
		CodexHome:     absHome,
		AuthPath:      filepath.Join(absHome, "auth.json"),
		CatalogDBPath: resolveDB("state_5.sqlite"),
		HistoryDBPath: resolveDB("thread_history_1.sqlite"),
	}, nil
}
