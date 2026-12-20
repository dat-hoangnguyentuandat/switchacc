// Reconstructed from switchacc.exe (.text 0x140b93e40..0x140b95620)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	assetNamePrefix     = "switchacc_"
	archiveAssetSuffix  = ".tar.gz"
	windowsMSIArchToken = "-windows-amd64"
)

func NormalizeVersionString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 0 && (trimmed[0] == 'v' || trimmed[0] == 'V') {
		return trimmed[1:]
	}
	return trimmed
}

func ParseSemVer(raw string) (SemVer, error) {
	norm := NormalizeVersionString(raw)
	if norm == "" {
		return SemVer{}, fmt.Errorf("%w: empty version string", ErrInvalidSemVer)
	}
	parts := strings.Split(norm, ".")
	if len(parts) != 3 {
		return SemVer{}, fmt.Errorf("%w: %q must have 3 dot-separated parts", ErrInvalidSemVer, raw)
	}
	var nums [3]int
	for i, part := range parts {
		if part == "" {
			return SemVer{}, fmt.Errorf("%w: empty segment in %q", ErrInvalidSemVer, raw)
		}
		if len(part) > 1 && part[0] == '0' {
			return SemVer{}, fmt.Errorf("%w: leading zero in segment %q of %q", ErrInvalidSemVer, part, raw)
		}
		for j := 0; j < len(part); j++ {
			if part[j] < '0' || part[j] > '9' {
				return SemVer{}, fmt.Errorf("%w: non-digit character in %q", ErrInvalidSemVer, raw)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return SemVer{}, fmt.Errorf("%w: invalid integer in %q", ErrInvalidSemVer, raw)
		}
		nums[i] = n
	}
	return SemVer{
		Major: nums[0],
		Minor: nums[1],
		Patch: nums[2],
		Raw:   fmt.Sprintf("%d.%d.%d", nums[0], nums[1], nums[2]),
	}, nil
}

func compareSemVer(a, b SemVer) int {
	if a.Major != b.Major {
		if a.Major > b.Major {
			return 1
		}
		return -1
	}
	if a.Minor != b.Minor {
		if a.Minor > b.Minor {
			return 1
		}
		return -1
	}
	if a.Patch != b.Patch {
		if a.Patch > b.Patch {
			return 1
		}
		return -1
	}
	return 0
}

func IsRemoteNewer(localRaw, remoteRaw string) (bool, SemVer, SemVer, error) {
	localVer, err := ParseSemVer(localRaw)
	if err != nil {
		return false, SemVer{}, SemVer{}, fmt.Errorf("local version: %w", err)
	}
	remoteVer, err := ParseSemVer(remoteRaw)
	if err != nil {
		return false, SemVer{}, SemVer{}, fmt.Errorf("remote version: %w", err)
	}
	return compareSemVer(remoteVer, localVer) > 0, localVer, remoteVer, nil
}

func MSIAssetNameForVersion(version string) (string, error) {
	v, err := ParseSemVer(version)
	if err != nil {
		return "", err
	}
	return assetNamePrefix + fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) + windowsMSIArchToken + ".msi", nil
}

func ArchiveAssetNameForTarget(version, targetOS, targetArch string) (string, error) {
	v, err := ParseSemVer(version)
	if err != nil {
		return "", err
	}
	osNorm := strings.ToLower(strings.TrimSpace(targetOS))
	archNorm := strings.ToLower(strings.TrimSpace(targetArch))
	if osNorm != "linux" && osNorm != "darwin" {
		return "", fmt.Errorf("%w: unsupported archive OS %q", ErrUnsupportedPlatform, targetOS)
	}
	if archNorm != "amd64" && archNorm != "arm64" {
		return "", fmt.Errorf("%w: unsupported archive arch %q", ErrUnsupportedPlatform, targetArch)
	}
	return fmt.Sprintf("%s%s-%s-%s%s", assetNamePrefix, fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch), osNorm, archNorm, archiveAssetSuffix), nil
}

func AssetNameForTarget(version, targetOS, targetArch string) (string, error) {
	osNorm := strings.ToLower(strings.TrimSpace(targetOS))
	archNorm := strings.ToLower(strings.TrimSpace(targetArch))
	switch osNorm {
	case "linux", "darwin":
		return ArchiveAssetNameForTarget(version, osNorm, archNorm)
	case "windows":
		if archNorm != "" && archNorm != "amd64" {
			return "", fmt.Errorf("%w: unsupported windows arch %q", ErrUnsupportedPlatform, targetArch)
		}
		return MSIAssetNameForVersion(version)
	default:
		return "", fmt.Errorf("%w: unsupported target %s/%s", ErrUnsupportedPlatform, targetOS, targetArch)
	}
}
