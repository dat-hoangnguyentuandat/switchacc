// Reconstructed from ceo-kit.exe (.text 0x1401bc1c0..0x1401bda80)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"switchacc/internal/platform/paths"
)

func switchaccInstallSubtrees() []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		clean := filepath.Clean(trimmed)
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}

	add(paths.InstallRootDir())
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, "AppData", "Local", "Programs", "switchacc"))
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		add(filepath.Join(localAppData, "Programs", "switchacc"))
	}
	return out
}

func canonicalInitDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("invalid workspace directory: %s", dir)
	}
	return filepath.Clean(abs), nil
}

func sameInitPathForOS(a, b, goos string) bool {
	ca := cleanInitPathForOS(a, goos)
	cb := cleanInitPathForOS(b, goos)
	if goos == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func cleanInitPathForOS(p, goos string) string {
	if goos == "windows" {
		return cleanWindowsInitPath(p)
	}
	return path.Clean(p)
}

func cleanWindowsInitPath(p string) string {
	s := strings.TrimSpace(p)
	if len(s) >= 8 && strings.EqualFold(s[:8], `\\?\UNC\`) {
		s = `\\` + s[8:]
	} else if len(s) >= 4 && s[:4] == `\\?\` {
		s = s[4:]
	}
	slashed := strings.ReplaceAll(s, `\`, "/")
	if strings.HasPrefix(slashed, "//") {
		rest := strings.TrimLeft(slashed, "/")
		host, afterHost, ok := strings.Cut(rest, "/")
		if ok {
			share, tail, hasTail := strings.Cut(afterHost, "/")
			base := `\\` + host + `\` + share
			if !hasTail || tail == "" {
				return base
			}
			cleanedTail := path.Clean("/" + tail)
			return base + strings.ReplaceAll(cleanedTail, "/", `\`)
		}
	}
	if len(slashed) >= 2 && slashed[1] == ':' {
		drive := slashed[:2]
		tail := slashed[2:]
		if tail == "" {
			return drive + `\`
		}
		cleanedTail := path.Clean("/" + tail)
		return drive + strings.ReplaceAll(cleanedTail, "/", `\`)
	}
	return strings.ReplaceAll(path.Clean(slashed), "/", `\`)
}

func insideInitPathForOS(target, base, goos string) bool {
	ct := cleanInitPathForOS(target, goos)
	cb := cleanInitPathForOS(base, goos)
	if sameInitPathForOS(ct, cb, goos) {
		return true
	}
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	prefix := cb
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if goos == "windows" {
		return strings.HasPrefix(strings.ToLower(ct), strings.ToLower(prefix))
	}
	return strings.HasPrefix(ct, prefix)
}

func validateInitRoot(root string) error {
	clean := cleanInitPathForOS(root, "windows")
	if filepath.Dir(clean) == clean {
		return fmt.Errorf("unsafe_workspace_root: volume/share root")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("cannot resolve HOME: %w", err)
	}
	canonHome, err := canonicalInitDir(home)
	if err != nil {
		return fmt.Errorf("cannot resolve HOME: %w", err)
	}
	if sameInitPathForOS(clean, canonHome, "windows") {
		return fmt.Errorf("unsafe_workspace_root: HOME")
	}

	blocked := []string{
		filepath.Join(canonHome, ".ceo-plugin"),
	}
	blocked = append(blocked, switchaccInstallSubtrees()...)
	if winDir := strings.TrimSpace(os.Getenv("WINDIR")); winDir != "" {
		blocked = append(blocked, winDir)
	}

	for _, b := range blocked {
		if abs, err := filepath.Abs(b); err == nil {
			if insideInitPathForOS(clean, abs, "windows") {
				return fmt.Errorf("unsafe_workspace_root: %s", root)
			}
			if resolved, err := filepath.EvalSymlinks(abs); err == nil {
				if insideInitPathForOS(clean, resolved, "windows") {
					return fmt.Errorf("unsafe_workspace_root: %s", root)
				}
			}
		}
	}
	return nil
}

func resolveInitRoot(startDir string, gitRunner *initGit) (string, bool, error) {
	canon, err := canonicalInitDir(startDir)
	if err != nil {
		return "", false, err
	}

	cur := canon
	for {
		gitMarker := filepath.Join(cur, ".git")
		info, statErr := os.Lstat(gitMarker)
		if statErr == nil {
			if !info.IsDir() && !info.Mode().IsRegular() {
				return "", false, fmt.Errorf("invalid_repository: unsupported .git marker")
			}
			if err := validateInitRoot(cur); err != nil {
				return "", false, err
			}
			if err := gitRunner.verifyRoot(cur); err != nil {
				return "", false, fmt.Errorf("invalid_repository: invalid .git marker at %s", cur)
			}
			return cur, true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	if err := validateInitRoot(canon); err != nil {
		return "", false, err
	}
	if inRepo, err := gitRunner.repository(canon); err != nil {
		return "", false, err
	} else if inRepo {
		return "", false, fmt.Errorf("invalid_repository: repository without a local .git boundary")
	}
	return canon, false, nil
}

func initRootGuard(root string) (func() error, error) {
	f, err := os.OpenFile(root, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	info, statErr := f.Stat()
	_ = f.Close()
	if statErr != nil {
		return nil, statErr
	}

	return func() error {
		curCanon, err := canonicalInitDir(root)
		if err != nil {
			return err
		}
		curInfo, err := os.Stat(curCanon)
		if err != nil {
			return err
		}
		if !sameInitPathForOS(curCanon, root, "windows") || !os.SameFile(info, curInfo) {
			return fmt.Errorf("workspace_changed: %s", root)
		}
		return validateInitRoot(curCanon)
	}, nil
}
