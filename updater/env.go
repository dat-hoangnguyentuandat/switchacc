// Reconstructed from switchacc.exe (.text 0x140b91aa0..0x140b93280)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"switchacc/internal/platform/paths"
)

const (
	stagingFolderName       = "switchacc_Update"
	legacyStagingFolderName = "AS_Auto_Switcher_Update"
)

func cleanAbsPath(p string) string {
	trimmed := strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"`))
	if trimmed == "" {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if abs, err := filepath.Abs(cleaned); err == nil {
		return abs
	}
	return cleaned
}

func IsDevRepoExecutable(exePath string, maxParentWalk int) bool {
	cleaned := cleanAbsPath(exePath)
	if cleaned == "" {
		return false
	}
	dir := filepath.Dir(cleaned)
	if maxParentWalk <= 0 {
		maxParentWalk = DefaultMaxParentWalk
	}
	for i := 0; i <= maxParentWalk; i++ {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return true
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

func normalizeWindowsInstallPath(p string) string {
	trimmed := strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"`))
	if trimmed == "" {
		return ""
	}
	return cleanAbsPath(trimmed)
}

func MatchInstallExecutable(exePath, installRoot string) bool {
	normExe := normalizeWindowsInstallPath(exePath)
	normRoot := normalizeWindowsInstallPath(installRoot)
	if normExe == "" || normRoot == "" {
		return false
	}
	expected := cleanAbsPath(filepath.Join(normRoot, "bin", "switchacc.exe"))
	return strings.EqualFold(normExe, expected)
}

func isPathTranslocated(p string) bool {
	s := strings.ToLower(filepath.ToSlash(strings.TrimSpace(p)))
	return strings.Contains(s, "/apptranslocation/")
}

func isDirWritable(dir string) bool {
	cleaned := cleanAbsPath(dir)
	if cleaned == "" {
		return false
	}
	info, err := os.Stat(cleaned)
	if err != nil || !info.IsDir() {
		return false
	}
	f, err := os.CreateTemp(cleaned, ".tcs-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func detectWindowsInstallMode(exePath, msiRegistrySubKey string, lookup RegistryLookupFunc) (InstallMode, string) {
	subKey := msiRegistrySubKey
	if strings.TrimSpace(subKey) == "" {
		subKey = DefaultMSIRegistrySubKey
	}
	if lookup == nil {
		lookup = defaultRegistryLookup
	}
	productCode, err := lookup(subKey, "ProductCode")
	if err != nil || strings.TrimSpace(productCode) == "" {
		return InstallModePortable, ""
	}
	installLoc, err := lookup(subKey, "InstallLocation")
	if err != nil || strings.TrimSpace(installLoc) == "" {
		return InstallModePortable, ""
	}
	normRoot := normalizeWindowsInstallPath(installLoc)
	if MatchInstallExecutable(exePath, normRoot) {
		return InstallModeMSI, normRoot
	}
	return InstallModePortable, ""
}

func resolveCanonicalPOSIXTargetRoot(mode InstallMode, installRoot string) string {
	cleaned := cleanAbsPath(installRoot)
	if cleaned == "" {
		return ""
	}
	switch mode {
	case InstallModeMacArchive:
		if strings.EqualFold(filepath.Base(cleaned), "AS Auto Switcher.app") {
			return filepath.Join(filepath.Dir(cleaned), "switchacc.app")
		}
	case InstallModeLinuxArchive:
		if strings.EqualFold(filepath.Base(cleaned), "as-auto-switcher") {
			return filepath.Join(filepath.Dir(cleaned), "switchacc")
		}
	}
	return cleaned
}

func DetectInstallMode(exePath, msiRegistrySubKey string, lookup RegistryLookupFunc) (InstallMode, string) {
	if strings.TrimSpace(exePath) == "" {
		if resolved, err := os.Executable(); err == nil {
			exePath = resolved
		}
	}
	return detectWindowsInstallMode(exePath, msiRegistrySubKey, lookup)
}

func resolveStagingDirForFolder(localAppDataDir, folderName string) string {
	base := cleanAbsPath(localAppDataDir)
	if base == "" {
		base = cleanAbsPath(paths.UpdaterStagingBaseDir())
	}
	if base == "" {
		return filepath.Join(cleanAbsPath(os.TempDir()), folderName)
	}
	return filepath.Join(base, "Temp", folderName)
}

func ResolveStagingPaths(mode InstallMode, targetVersion, exePath, localAppDataDir string) (StagingPaths, error) {
	targetOS := runtime.GOOS
	switch mode {
	case InstallModeMSI:
		targetOS = "windows"
	case InstallModeMacArchive:
		targetOS = "darwin"
	case InstallModeLinuxArchive:
		targetOS = "linux"
	}
	return ResolveStagingPathsForTarget(mode, targetVersion, exePath, localAppDataDir, targetOS, runtime.GOARCH)
}

func ResolveStagingPathsForTarget(mode InstallMode, targetVersion, exePath, localAppDataDir, targetOS, targetArch string) (StagingPaths, error) {
	if !mode.IsAutoUpdatable() {
		return StagingPaths{}, fmt.Errorf("%w: staging is only supported for auto-updatable installs (got %q)", ErrUnsupportedPlatform, mode)
	}
	ver, err := ParseSemVer(targetVersion)
	if err != nil {
		return StagingPaths{}, err
	}
	verStr := fmt.Sprintf("%d.%d.%d", ver.Major, ver.Minor, ver.Patch)

	var (
		assetName string
		logName   string
	)
	switch mode {
	case InstallModeMSI:
		assetName, err = MSIAssetNameForVersion(verStr)
		logName = fmt.Sprintf("msi_update_%s.log", verStr)
	case InstallModeMacArchive:
		osName := targetOS
		if strings.TrimSpace(osName) == "" {
			osName = "darwin"
		}
		archName := targetArch
		if strings.TrimSpace(archName) == "" {
			archName = runtime.GOARCH
		}
		assetName, err = ArchiveAssetNameForTarget(verStr, osName, archName)
		logName = fmt.Sprintf("archive_update_%s.log", verStr)
	case InstallModeLinuxArchive:
		osName := targetOS
		if strings.TrimSpace(osName) == "" {
			osName = "linux"
		}
		archName := targetArch
		if strings.TrimSpace(archName) == "" {
			archName = runtime.GOARCH
		}
		assetName, err = ArchiveAssetNameForTarget(verStr, osName, archName)
		logName = fmt.Sprintf("archive_update_%s.log", verStr)
	default:
		return StagingPaths{}, fmt.Errorf("%w: unsupported install mode %q", ErrUnsupportedPlatform, mode)
	}
	if err != nil {
		return StagingPaths{}, err
	}

	stagingDir := resolveStagingDirForFolder(localAppDataDir, stagingFolderName)
	return StagingPaths{
		StagingDir:   stagingDir,
		DownloadPath: filepath.Join(stagingDir, assetName+".download"),
		StagedPath:   filepath.Join(stagingDir, assetName),
		TempLogPath:  filepath.Join(stagingDir, logName),
		AssetName:    assetName,
	}, nil
}
