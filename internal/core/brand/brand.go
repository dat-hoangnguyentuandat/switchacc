// Reconstructed from switchacc.exe (.text 0x1401b2ea0..0x1401b2f40)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package brand

import (
	"os"
	"strings"
)

// GetenvWithLegacy returns the trimmed value of the primary environment variable,
// falling back to legacy when primary is empty.
func GetenvWithLegacy(primary, legacy string) string {
	if v := strings.TrimSpace(os.Getenv(primary)); v != "" {
		return v
	}
	if legacy == "" {
		return ""
	}
	return strings.TrimSpace(os.Getenv(legacy))
}
