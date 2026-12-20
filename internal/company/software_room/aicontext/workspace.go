// Reconstructed from ceo-kit.exe (.text 0x1401c5f00..0x1401c67c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveWorkspace resolves the nearest valid Git workspace root starting from dir.
func ResolveWorkspace(dir string) (string, string) {
	if strings.TrimSpace(dir) == "" {
		return "", "workspace_unresolved"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "workspace_unresolved"
	}
	if reason := validateRoot(abs); reason != "" {
		return "", reason
	}

	cur := abs
	for {
		gitPath := filepath.Join(cur, ".git")
		if _, err := os.Stat(gitPath); err == nil {
			if reason := validateRoot(cur); reason != "" {
				return "", reason
			}
			return cur, ""
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", "workspace_unresolved"
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	if reason := validateRoot(abs); reason != "" {
		return "", reason
	}
	return abs, ""
}

func validateRoot(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		return fmt.Sprintf("invalid workspace directory: %s", root)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return fmt.Sprintf("invalid workspace directory: %s", root)
	}

	if filepath.Dir(abs) == abs {
		return "unsafe_workspace_root"
	}

	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		if homeAbs, err := filepath.Abs(home); err == nil {
			if sameInitPathForOS(abs, homeAbs, "windows") {
				return "unsafe_workspace_root"
			}
			if homeResolved, err := filepath.EvalSymlinks(homeAbs); err == nil {
				if sameInitPathForOS(abs, homeResolved, "windows") {
					return "unsafe_workspace_root"
				}
			}
			legacyDir := filepath.Join(homeAbs, ".ceo-plugin")
			if insideInitPathForOS(abs, legacyDir, "windows") {
				return "unsafe_workspace_root"
			}
		}
	}

	for _, blocked := range switchaccInstallSubtrees() {
		if insideInitPathForOS(abs, blocked, "windows") {
			return "unsafe_workspace_root"
		}
		if resolved, err := filepath.EvalSymlinks(blocked); err == nil {
			if insideInitPathForOS(abs, resolved, "windows") {
				return "unsafe_workspace_root"
			}
		}
	}

	if winDir := strings.TrimSpace(os.Getenv("WINDIR")); winDir != "" {
		if winAbs, err := filepath.Abs(winDir); err == nil {
			if insideInitPathForOS(abs, winAbs, "windows") {
				return "unsafe_workspace_root"
			}
		}
	}
	return ""
}
