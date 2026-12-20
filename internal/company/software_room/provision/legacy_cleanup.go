// Reconstructed from ceo-kit.exe (.text 0x1401ee6a0..0x1401effe0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package provision

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/platform/installstate"
)

var legacyDesktopShortcutNames = []string{
	"CEO Plugin Guide.lnk",
	"CEO Plugin.lnk",
}

func legacyMCPInstructionDirs(home, appData string) []string {
	dirs := []string{
		filepath.Join(home, ".gemini", "antigravity", "mcp", "ceo-plugin"),
		filepath.Join(home, ".codex", "mcp", "ceo-plugin"),
		filepath.Join(home, ".cursor", "mcp", "ceo-plugin"),
		filepath.Join(home, ".claude", "mcp", "ceo-plugin"),
	}
	if strings.TrimSpace(appData) != "" {
		dirs = append(dirs, filepath.Join(appData, "Claude", "mcp", "ceo-plugin"))
	} else {
		dirs = append(dirs, filepath.Join(home, "AppData", "Roaming", "Claude", "mcp", "ceo-plugin"))
	}
	return dirs
}

func candidateLegacyGuideDirs(legacyRoot string) []string {
	var out []string
	add := func(p string) {
		c := filepath.Clean(p)
		for _, existing := range out {
			if sameCleanPath(existing, c) {
				return
			}
		}
		out = append(out, c)
	}

	abs, err := filepath.Abs(legacyRoot)
	if err != nil {
		abs = filepath.Clean(legacyRoot)
	}
	add(filepath.Join(abs, "Guide"))

	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		add(filepath.Join(resolved, "Guide"))
	}
	if parentResolved, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		add(filepath.Join(parentResolved, filepath.Base(abs), "Guide"))
	}
	return out
}

func targetPointsInsideLegacyGuide(target string, guideDirs []string) bool {
	abs, err := filepath.Abs(target)
	if err != nil {
		abs = filepath.Clean(target)
	}
	candidates := []string{filepath.Clean(abs)}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		candidates = append(candidates, filepath.Clean(resolved))
	} else if parentResolved, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		candidates = append(candidates, filepath.Clean(filepath.Join(parentResolved, filepath.Base(abs))))
	}

	for _, c := range candidates {
		for _, g := range guideDirs {
			if sameCleanPath(c, g) || isStrictSubpath(c, g) {
				return true
			}
		}
	}
	return false
}

func purgeLegacyDesktopShortcuts(desktopDir, legacyRoot string) error {
	dir := strings.TrimSpace(desktopDir)
	if dir == "" {
		return nil
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}

	var errs []error
	for _, name := range legacyDesktopShortcutNames {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err == nil {
			if rmErr := os.Remove(p); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				errs = append(errs, rmErr)
			}
		}
	}

	guideDirs := candidateLegacyGuideDirs(legacyRoot)
	for _, linkName := range []string{"CEO Plugin Guide", "CEO-Plugin-Guide"} {
		p := filepath.Join(dir, linkName)
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		target, err := os.Readlink(p)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		if targetPointsInsideLegacyGuide(target, guideDirs) {
			if rmErr := os.Remove(p); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				errs = append(errs, rmErr)
			}
		}
	}
	return errors.Join(errs...)
}

func purgeLegacyArtifactsInternal(opts resolvedOptions) error {
	var errs []error

	// Remove legacy mcp/ceo-plugin instruction directories.
	seen := make(map[string]struct{})
	for _, dir := range legacyMCPInstructionDirs(opts.HomeDir, opts.AppDataDir) {
		clean := filepath.Clean(dir)
		key := strings.ToLower(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		info, err := os.Lstat(clean)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(clean)
		} else {
			if rmErr := os.RemoveAll(clean); rmErr != nil {
				errs = append(errs, rmErr)
			}
		}
		parent := filepath.Dir(clean)
		if entries, err := os.ReadDir(parent); err == nil && len(entries) == 0 {
			_ = os.Remove(parent)
		}
	}

	legacyRoot := filepath.Join(opts.HomeDir, ".ceo-plugin")
	if err := purgeLegacyDesktopShortcuts(opts.DesktopDir, legacyRoot); err != nil {
		errs = append(errs, err)
	}
	if err := runCleanupLegacySystem(); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}

	if info, err := os.Lstat(legacyRoot); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(legacyRoot)
		} else if !isDevRepositoryDir(legacyRoot) {
			legacyBinDir := filepath.Join(legacyRoot, "bin")
			installstate.PruneRetiredEngines(legacyBinDir)
			if err := installstate.NoRunningEngine(legacyBinDir); err != nil {
				errs = append(errs, err)
			} else {
				_ = os.RemoveAll(filepath.Join(legacyRoot, "Guide"))
				_ = os.RemoveAll(filepath.Join(legacyRoot, "update"))
				_ = os.Remove(filepath.Join(legacyRoot, ".installation-id"))
				_ = os.Remove(filepath.Join(legacyRoot, "ceo-plugin-uninstall.exe"))
				if rmErr := os.RemoveAll(legacyRoot); rmErr != nil {
					errs = append(errs, rmErr)
				}
			}
		}
	}

	return errors.Join(errs...)
}
