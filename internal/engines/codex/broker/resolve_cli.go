package broker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/engines/codex/connector"
	"switchacc/internal/platform/paths"
)

func canonicalPath(p string) string {
	cleaned := paths.CleanAbs(p)
	if cleaned == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && strings.TrimSpace(resolved) != "" {
		return paths.CleanAbs(resolved)
	}
	return cleaned
}

func isWithinDir(target, dir string) bool {
	if target == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(strings.ToLower(dir), strings.ToLower(target))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

func isBrokerOrSelfPath(candidate, selfAbs, selfCanon, brokerDirAbs, brokerDirCanon string) bool {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return true
	}
	base := strings.ToLower(filepath.Base(trimmed))
	if base == strings.ToLower("codex-broker") || base == strings.ToLower("codex-broker.exe") {
		return true
	}
	candAbs := paths.CleanAbs(trimmed)
	candCanon := canonicalPath(trimmed)

	if selfAbs != "" && (strings.EqualFold(candAbs, selfAbs) || strings.EqualFold(candCanon, selfAbs)) {
		return true
	}
	if selfCanon != "" && (strings.EqualFold(candAbs, selfCanon) || strings.EqualFold(candCanon, selfCanon)) {
		return true
	}
	if brokerDirAbs != "" && (isWithinDir(candAbs, brokerDirAbs) || isWithinDir(candCanon, brokerDirAbs)) {
		return true
	}
	if brokerDirCanon != "" && (isWithinDir(candAbs, brokerDirCanon) || isWithinDir(candCanon, brokerDirCanon)) {
		return true
	}
	return false
}

func isDirectlyExecutableBinary(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	info, err := os.Stat(trimmed)
	if err != nil || info.IsDir() {
		return false
	}
	return strings.EqualFold(filepath.Ext(trimmed), ".exe")
}

// ResolveRealCodexCLI locates the real native codex.exe binary, skipping broker/self binaries.
func ResolveRealCodexCLI(env []string, selfExe string) (string, error) {
	selfExe = strings.TrimSpace(selfExe)
	if selfExe == "" {
		selfExe, _ = os.Executable()
	}
	selfAbs := paths.CleanAbs(selfExe)
	selfCanon := canonicalPath(selfExe)
	brokerDir := paths.CodexBrokerCacheDir()
	brokerDirAbs := paths.CleanAbs(brokerDir)
	brokerDirCanon := canonicalPath(brokerDir)

	accept := func(candidate string) (string, bool) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return "", false
		}
		if isBrokerOrSelfPath(candidate, selfAbs, selfCanon, brokerDirAbs, brokerDirCanon) {
			return "", false
		}
		if !isDirectlyExecutableBinary(candidate) {
			return "", false
		}
		return paths.CleanAbs(candidate), true
	}

	if explicit := lookupEnvSlice(env, EnvRealCLI); explicit != "" {
		if resolved, ok := accept(explicit); ok {
			return resolved, nil
		}
	}

	var extra []string
	if cliPath := strings.TrimSpace(lookupEnvSlice(env, "CODEX_CLI_PATH")); cliPath != "" {
		extra = append(extra, cliPath)
	}
	for _, cand := range connector.FindCodexBinaryCandidates(extra...) {
		if resolved, ok := accept(cand.Path); ok {
			return resolved, nil
		}
	}

	if staged, _, err := connector.StageMSIXCodexBinary(context.Background(), ""); err == nil {
		if resolved, ok := accept(staged); ok {
			return resolved, nil
		}
	}

	return "", fmt.Errorf("%w: exhausted TCS_CODEX_REAL_CLI, native candidates, and MSIX staging", ErrRealCodexNotFound)
}

// BuildChildEnv strips TCS_CODEX_* broker variables and sets CODEX_CLI_PATH / CODEX_APP_RUNTIME_CLI_PATH.
func BuildChildEnv(parentEnv []string, realCodexPath string) []string {
	cleaned := paths.CleanAbs(realCodexPath)
	out := make([]string, 0, len(parentEnv)+2)
	for _, entry := range parentEnv {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			out = append(out, entry)
			continue
		}
		key := strings.ToUpper(entry[:idx])
		if strings.HasPrefix(key, "TCS_CODEX_") ||
			key == "CODEX_CLI_PATH" ||
			key == "CODEX_APP_RUNTIME_CLI_PATH" {
			continue
		}
		out = append(out, entry)
	}
	if cleaned != "" {
		out = append(out, "CODEX_CLI_PATH="+cleaned)
		out = append(out, "CODEX_APP_RUNTIME_CLI_PATH="+cleaned)
	}
	return out
}
