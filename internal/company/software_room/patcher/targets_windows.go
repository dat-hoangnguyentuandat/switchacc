//go:build windows

// Reconstructed from ceo-kit.exe (.text 0x1401b88a0..0x1401b8ee0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package patcher

import (
	"os"
	"path/filepath"
)

// GlobalTargets returns the default Windows MCP client configuration targets.
func GlobalTargets() ([]Target, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	appData := os.Getenv("APPDATA")
	return GlobalTargetsForHome(home, appData), nil
}

// GlobalTargetsForHome builds the Windows MCP client targets for a given home and APPDATA directory.
func GlobalTargetsForHome(home, appData string) []Target {
	targets := []Target{
		{
			Name:   "Antigravity",
			Path:   filepath.Join(home, ".gemini", "config", "mcp_config.json"),
			Format: FormatJSON,
		},
		{
			Name:   "Codex",
			Path:   filepath.Join(home, ".codex", "config.toml"),
			Format: FormatTOML,
		},
		{
			Name:   "Cursor",
			Path:   filepath.Join(home, ".cursor", "mcp.json"),
			Format: FormatJSON,
		},
	}

	if appData != "" {
		targets = append(targets, Target{
			Name:   "Claude",
			Path:   filepath.Join(appData, "Claude", "claude_desktop_config.json"),
			Format: FormatJSON,
		})
	} else {
		targets = append(targets, Target{
			Name:   "Claude",
			Path:   filepath.Join(home, "AppData", "Roaming", "Claude", "claude_desktop_config.json"),
			Format: FormatJSON,
		})
	}

	targets = append(targets, Target{
		Name:            "ClaudeCode",
		Path:            filepath.Join(home, ".claude.json"),
		Format:          FormatJSON,
		RequireExisting: !HasClaudeCodeCLI(home),
	})

	return targets
}
