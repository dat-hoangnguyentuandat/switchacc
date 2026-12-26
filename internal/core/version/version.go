// Reconstructed from switchacc.exe & Uninstall.exe (.text 0x1401b8aa0..0x1401b8ba0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package version

import "fmt"

var (
	// Version is injected via -ldflags "-X 'switchacc/internal/core/version.Version=1.5.34'".
	Version = "1.5.34"
	// GitCommit is injected via -ldflags "-X 'switchacc/internal/core/version.GitCommit=358335d'".
	GitCommit = "358335d"
)

// GetBuildInfo formats the build version and optional git commit string.
func GetBuildInfo() string {
	if GitCommit != "" {
		return fmt.Sprintf("Version %s (commit %s)", Version, GitCommit)
	}
	return fmt.Sprintf("Version %s", Version)
}
