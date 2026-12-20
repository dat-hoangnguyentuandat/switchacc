// Reconstructed from ceo-kit.exe (.text 0x1401b63a0..0x1401b64c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package patcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// HasClaudeCodeCLI reports whether Claude Code CLI appears to be installed for homeDir.
func HasClaudeCodeCLI(homeDir string) bool {
	home := strings.TrimSpace(homeDir)
	if home != "" {
		if _, err := os.Stat(filepath.Join(home, ".claude.json")); err == nil {
			return true
		}
		if _, err := os.Stat(filepath.Join(home, ".claude")); err == nil {
			return true
		}
	}
	_, err := exec.LookPath("claude")
	return err == nil
}
