//go:build windows

// Reconstructed from ceo-kit.exe (.text 0x1401c57a0..0x1401c5f00)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"path/filepath"

	"switchacc/internal/company/software_room/patcher"
)

// InstructionTarget identifies a single IDE/client MCP instructions.md destination.
type InstructionTarget struct {
	Name     string
	Path     string
	Detected bool
}

// DefaultInstructionTargets returns the default Windows MCP instructions.md targets.
func DefaultInstructionTargets(home, appData string) []InstructionTarget {
	targets := []InstructionTarget{
		{
			Name:     "Antigravity",
			Path:     filepath.Join(home, ".gemini", "antigravity", "mcp", "ceo-kit", "instructions.md"),
			Detected: true,
		},
		{
			Name:     "Codex",
			Path:     filepath.Join(home, ".codex", "mcp", "ceo-kit", "instructions.md"),
			Detected: true,
		},
		{
			Name:     "Cursor",
			Path:     filepath.Join(home, ".cursor", "mcp", "ceo-kit", "instructions.md"),
			Detected: true,
		},
	}

	if appData != "" {
		targets = append(targets, InstructionTarget{
			Name:     "Claude",
			Path:     filepath.Join(appData, "Claude", "mcp", "ceo-kit", "instructions.md"),
			Detected: true,
		})
	} else {
		targets = append(targets, InstructionTarget{
			Name:     "Claude",
			Path:     filepath.Join(home, "AppData", "Roaming", "Claude", "mcp", "ceo-kit", "instructions.md"),
			Detected: true,
		})
	}

	targets = append(targets, InstructionTarget{
		Name:     "ClaudeCode",
		Path:     filepath.Join(home, ".claude", "mcp", "ceo-kit", "instructions.md"),
		Detected: patcher.HasClaudeCodeCLI(home),
	})

	return targets
}
