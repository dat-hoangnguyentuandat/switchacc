package connector

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"switchacc/internal/platform/paths"
)

var (
	ErrCodexBinaryNotFound    = errors.New("codex binary not found")
	ErrScriptWrapperNotDirect = errors.New("codex script wrapper cannot be executed directly")
)

type CodexBinaryCandidate struct {
	Path   string
	Source string
}

func isRegularExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isDirectNativeExecutable(path string) bool {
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

func resolveWindowsCmdWrapperToNativeExe(wrapperPath string) string {
	cleaned := paths.CleanAbs(wrapperPath)
	if cleaned == "" {
		return ""
	}
	lower := strings.ToLower(cleaned)
	if !strings.HasSuffix(lower, ".cmd") && !strings.HasSuffix(lower, ".bat") && !strings.HasSuffix(lower, ".ps1") {
		return ""
	}
	dir := filepath.Dir(cleaned)
	candidates := []string{
		filepath.Join(dir, "node_modules", "@openai", "codex", "vendor", "x86_64-pc-windows-msvc", "codex", "codex.exe"),
		filepath.Join(dir, "node_modules", "@openai", "codex", "bin", "codex.exe"),
		filepath.Join(dir, "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "codex", "codex.exe"),
		filepath.Join(dir, "node_modules", "@openai", "codex-win32-x64", "bin", "codex.exe"),
		filepath.Join(dir, "codex.exe"),
	}
	for _, cand := range candidates {
		if isDirectNativeExecutable(cand) {
			return paths.CleanAbs(cand)
		}
	}
	return ""
}

func classifyCandidateSource(path string) string {
	norm := strings.ToLower(filepath.ToSlash(path))
	switch {
	case strings.Contains(norm, "/openai/codex/bin/"):
		return "localappdata"
	case strings.Contains(norm, "/packages/app-server-daemon/"):
		return "codex_daemon"
	case strings.Contains(norm, "/node_modules/@openai/"):
		return "node_vendor"
	case strings.Contains(norm, "/extensions/openai.chatgpt-"):
		return "ide_extension"
	case strings.Contains(norm, "/plugins/.plugin-appserver/"):
		return "codex_plugin"
	case strings.Contains(norm, "/.cargo/bin/"):
		return "cargo"
	default:
		return "path"
	}
}

func sameCandidatePath(a, b string) bool {
	ca := paths.CleanAbs(a)
	cb := paths.CleanAbs(b)
	return ca != "" && cb != "" && strings.EqualFold(ca, cb)
}

func FindCodexBinaryCandidates(extraPaths ...string) []CodexBinaryCandidate {
	var out []CodexBinaryCandidate

	addCandidate := func(rawPath, source string) {
		trimmed := strings.TrimSpace(rawPath)
		if trimmed == "" {
			return
		}
		if resolved := resolveWindowsCmdWrapperToNativeExe(trimmed); resolved != "" {
			trimmed = resolved
			if source == "" || source == "path" {
				source = classifyCandidateSource(trimmed)
			}
		}
		if !isDirectNativeExecutable(trimmed) {
			return
		}
		cleaned := paths.CleanAbs(trimmed)
		for _, existing := range out {
			if sameCandidatePath(existing.Path, cleaned) {
				return
			}
		}
		if source == "" {
			source = classifyCandidateSource(cleaned)
		}
		out = append(out, CodexBinaryCandidate{
			Path:   cleaned,
			Source: source,
		})
	}

	for _, p := range extraPaths {
		addCandidate(p, "override")
	}
	if envPath := strings.TrimSpace(os.Getenv("CODEX_CLI_PATH")); envPath != "" {
		addCandidate(envPath, "env")
	}
	for _, p := range paths.CodexBinaryCandidates() {
		addCandidate(p, classifyCandidateSource(p))
	}
	if lp, err := exec.LookPath("codex.exe"); err == nil && lp != "" {
		addCandidate(lp, "path")
	}
	if lp, err := exec.LookPath("codex"); err == nil && lp != "" {
		addCandidate(lp, "path")
	}
	return out
}
