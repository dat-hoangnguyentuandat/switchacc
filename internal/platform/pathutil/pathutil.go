// Reconstructed from ceo-kit.exe (.text 0x1401ed900..0x1401eda20)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package pathutil

import (
	"path/filepath"
	"strings"
)

func samePath(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	return strings.EqualFold(ca, cb)
}

func isOwnedBinPath(entry, targetDir string) bool {
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return false
	}
	return samePath(filepath.Clean(trimmed), targetDir)
}
