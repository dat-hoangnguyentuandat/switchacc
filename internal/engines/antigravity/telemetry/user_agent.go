package telemetry

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
)

const (
	defaultCloudCodeVersion  = "2.41.1"
	minCloudCodeVersion      = "2.41.1"
	defaultCloudCodeCL       = "1044616450"
	cloudCodeVersionCacheTTL = 5 * time.Minute
)

type versionDiscoveryDeps struct {
	readDaemonLSVersion func() string
	appBinaryCandidates func() []string
	readAppVersion      func(string) (string, error)
}

var (
	versionDepsMu sync.RWMutex
	versionDeps   = versionDiscoveryDeps{
		readDaemonLSVersion: connector.ReadLatestDaemonHubLSVersion,
		appBinaryCandidates: paths.AntigravityAppBinaryCandidates,
		readAppVersion:      proc.ReadAppVersion,
	}

	versionCacheMu        sync.RWMutex
	cachedCloudCodeVer    string
	cachedCloudCodeVerExp time.Time
)

func currentVersionDiscoveryDeps() versionDiscoveryDeps {
	versionDepsMu.RLock()
	defer versionDepsMu.RUnlock()
	return versionDeps
}

func parseMajorMinorPatch(v string) (int, int, int, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(trimmed, "-+ "); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	parts := strings.Split(trimmed, ".")
	if len(parts) < 2 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, 0, false
	}
	patch := 0
	if len(parts) >= 3 {
		if p, err3 := strconv.Atoi(parts[2]); err3 == nil {
			patch = p
		}
	}
	return maj, min, patch, true
}

func isSemverGreaterOrEqual(a, b string) bool {
	aMaj, aMin, aPatch, aOK := parseMajorMinorPatch(a)
	bMaj, bMin, bPatch, bOK := parseMajorMinorPatch(b)
	if !aOK || !bOK {
		return false
	}
	if aMaj != bMaj {
		return aMaj > bMaj
	}
	if aMin != bMin {
		return aMin > bMin
	}
	return aPatch >= bPatch
}

func resolveCloudCodeVersion() string {
	if envVer := strings.TrimSpace(os.Getenv("ANTIGRAVITY_CLOUD_CODE_VERSION")); envVer != "" {
		return envVer
	}
	now := time.Now()
	versionCacheMu.RLock()
	if cachedCloudCodeVer != "" && now.Before(cachedCloudCodeVerExp) {
		v := cachedCloudCodeVer
		versionCacheMu.RUnlock()
		return v
	}
	versionCacheMu.RUnlock()

	deps := currentVersionDiscoveryDeps()
	best := defaultCloudCodeVersion
	if deps.readDaemonLSVersion != nil {
		if v := strings.TrimSpace(deps.readDaemonLSVersion()); v != "" && isSemverGreaterOrEqual(v, minCloudCodeVersion) {
			best = v
		}
	}
	if deps.appBinaryCandidates != nil && deps.readAppVersion != nil {
		for _, cand := range deps.appBinaryCandidates() {
			if v, err := deps.readAppVersion(cand); err == nil && strings.TrimSpace(v) != "" {
				if isSemverGreaterOrEqual(v, best) {
					best = strings.TrimSpace(v)
				}
			}
		}
	}

	versionCacheMu.Lock()
	cachedCloudCodeVer = best
	cachedCloudCodeVerExp = time.Now().Add(cloudCodeVersionCacheTTL)
	versionCacheMu.Unlock()
	return best
}

// BuildCloudCodeHubUserAgent builds the User-Agent string expected by Cloud Code quota/model endpoints (matches original The_CompanyS.exe).
func BuildCloudCodeHubUserAgent() string {
	ver := resolveCloudCodeVersion()
	return fmt.Sprintf("antigravity/hub/%s (aidev_client; os_type=%s; arch=%s; cl=%s)", ver, runtime.GOOS, runtime.GOARCH, defaultCloudCodeCL)
}
