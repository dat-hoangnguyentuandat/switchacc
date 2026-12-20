//go:build windows

package broker

import (
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/platform/paths"
)

const defaultCodexPackageFamilyName = "OpenAI.Codex_2p2nqsd0c76g0"

// RestoreDesktopRuntimeArgsAndEnv restores Windows MSIX sandbox package family env and
// bundled MCP launch-cwd arguments when running Codex app-server through the broker.
func RestoreDesktopRuntimeArgsAndEnv(args []string, env []string, realCodexPath string) ([]string, []string) {
	outArgs := make([]string, len(args))
	copy(outArgs, args)
	outEnv := make([]string, len(env))
	copy(outEnv, env)

	if strings.TrimSpace(lookupEnvSlice(outEnv, "CODEX_WINDOWS_SANDBOX_PACKAGE_FAMILY")) == "" {
		pkg := paths.CodexMSIXPackage()
		if strings.TrimSpace(pkg.PackageFullName) != "" {
			family := derivePackageFamilyName(pkg.PackageFullName)
			outEnv = setEnvKey(outEnv, "CODEX_WINDOWS_SANDBOX_PACKAGE_FAMILY", family)
		}
	}

	if !shouldRestoreWindowsMCPArgs(outArgs) {
		return outArgs, outEnv
	}

	hasNode := strings.TrimSpace(lookupEnvSlice(outEnv, "CODEX_MCP_NODE_PATH")) != ""
	if !hasNode && realCodexPath != "" {
		nodeRepl := filepath.Join(filepath.Dir(realCodexPath), "node_repl.exe")
		if info, err := os.Stat(nodeRepl); err == nil && !info.IsDir() {
			hasNode = true
		}
	}
	if !hasNode {
		return outArgs, outEnv
	}

	codexHome := resolveCodexHomeFromEnv(outEnv)
	if codexHome == "" {
		return outArgs, outEnv
	}

	hasPluginMCP := false
	hasMCP := false
	for _, a := range outArgs {
		if a == "--plugin-mcp-launch-cwd" || strings.HasPrefix(a, "--plugin-mcp-launch-cwd=") {
			hasPluginMCP = true
		}
		if a == "--mcp-launch-cwd" || strings.HasPrefix(a, "--mcp-launch-cwd=") {
			hasMCP = true
		}
	}

	if !hasPluginMCP {
		outArgs = append(outArgs,
			"--plugin-mcp-launch-cwd", "unified-computer-use@openai-bundled", "cua_repl", codexHome,
		)
	}
	if !hasMCP {
		outArgs = append(outArgs,
			"--mcp-launch-cwd", "node_repl", codexHome,
			"--mcp-launch-cwd", "artifact_session", codexHome,
		)
	}

	return outArgs, outEnv
}

func derivePackageFamilyName(packageFullName string) string {
	trimmed := strings.TrimSpace(packageFullName)
	if trimmed == "" {
		return defaultCodexPackageFamilyName
	}
	parts := strings.Split(trimmed, "_")
	if len(parts) < 5 {
		return defaultCodexPackageFamilyName
	}
	name := parts[0]
	pubID := parts[len(parts)-1]
	if name == "" || pubID == "" {
		return defaultCodexPackageFamilyName
	}
	return name + "_" + pubID
}

func shouldRestoreWindowsMCPArgs(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1] == "app-server"
			}
			return false
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && flagsTakingValue[arg] {
				i++
			}
			continue
		}
		return arg == "app-server"
	}
	return false
}

func resolveCodexHomeFromEnv(env []string) string {
	if h := strings.TrimSpace(lookupEnvSlice(env, "CODEX_HOME")); h != "" {
		return paths.CleanAbs(h)
	}
	if up := strings.TrimSpace(lookupEnvSlice(env, "USERPROFILE")); up != "" {
		return paths.CleanAbs(filepath.Join(up, ".codex"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return paths.CleanAbs(filepath.Join(strings.TrimSpace(home), ".codex"))
	}
	return ""
}

func setEnvKey(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		idx := strings.IndexByte(entry, '=')
		if idx > 0 && strings.EqualFold(entry[:idx], key) {
			if !replaced {
				out = append(out, key+"="+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, key+"="+value)
	}
	return out
}
