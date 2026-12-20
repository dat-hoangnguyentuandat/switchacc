//go:build windows

package paths

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// CodexMSIXPackageInfo describes an installed OpenAI.Codex MSIX package.
type CodexMSIXPackageInfo struct {
	PackageFullName string
	PackageRootDir  string
	CodexExePath    string
}

// InstallRootDir returns the default per-user installation root (%LocalAppData%\Programs\switchacc).
func InstallRootDir() string {
	return installRootDirForFolder("switchacc")
}

func installRootDirForFolder(folder string) string {
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return CleanAbs(filepath.Join(localAppData, "Programs", folder))
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cacheDir) != "" {
		return CleanAbs(filepath.Join(cacheDir, "Programs", folder))
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return CleanAbs(filepath.Join(cfgDir, folder))
	}
	return ""
}

func userHomeDir() string {
	if home := strings.TrimSpace(os.Getenv("USERPROFILE")); home != "" {
		return home
	}
	if home, err := os.UserHomeDir(); err == nil {
		return strings.TrimSpace(home)
	}
	return ""
}

func appendUniqueWindowsPath(dst *[]string, seen map[string]struct{}, p string) {
	cleaned := CleanAbs(p)
	if cleaned == "" {
		return
	}
	key := strings.ToLower(cleaned)
	if _, ok := seen[key]; ok {
		return
	}
	seen[key] = struct{}{}
	*dst = append(*dst, cleaned)
}

func appendExistingWindowsFile(dst *[]string, seen map[string]struct{}, p string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return
	}
	appendUniqueWindowsPath(dst, seen, p)
}

func appendSortedGlob(dst *[]string, seen map[string]struct{}, pattern string) {
	for _, match := range sortedGlobFiles(pattern) {
		appendUniqueWindowsPath(dst, seen, match)
	}
}

// LegacyDataBackupDir returns the backup directory for legacy AS Auto Switcher data.
func LegacyDataBackupDir(baseDir string) string {
	root := CleanAbs(baseDir)
	if root == "" {
		root = InstallRootDir()
	}
	if root == "" {
		return ""
	}
	return CleanAbs(filepath.Join(root, ".legacy_backup_as_auto_switcher"))
}

// ChromeUserDataDirs returns candidate Chrome User Data directories on Windows.
func ChromeUserDataDirs() []string {
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" {
		return nil
	}
	return []string{filepath.Join(localAppData, "Google", "Chrome", "User Data")}
}

// AntigravityAppStoragePath returns the Antigravity desktop app storage JSON path.
func AntigravityAppStoragePath() string {
	if override := strings.TrimSpace(os.Getenv("ANTIGRAVITY_APP_STORAGE_PATH")); override != "" {
		return CleanAbs(override)
	}
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		return ""
	}
	return CleanAbs(filepath.Join(appData, "Antigravity", "app_storage.json"))
}

// AntigravityAppBinaryCandidates returns candidate paths for Antigravity.exe.
func AntigravityAppBinaryCandidates() []string {
	var out []string
	if override := strings.TrimSpace(os.Getenv("ANTIGRAVITY_APP_PATH")); override != "" {
		out = append(out, CleanAbs(override))
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		out = append(out, filepath.Join(localAppData, "Programs", "antigravity", "Antigravity.exe"))
	}
	if programFiles := strings.TrimSpace(os.Getenv("ProgramFiles")); programFiles != "" {
		out = append(out, filepath.Join(programFiles, "Antigravity", "Antigravity.exe"))
	}
	return out
}

// AntigravityCLIBinaryCandidates returns deduplicated candidate paths for agy.exe.
func AntigravityCLIBinaryCandidates() []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		cleaned := CleanAbs(p)
		if cleaned == "" {
			return
		}
		key := strings.ToLower(cleaned)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, cleaned)
	}
	if override := strings.TrimSpace(os.Getenv("ANTIGRAVITY_CLI_BIN")); override != "" {
		add(override)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		add(filepath.Join(localAppData, "agy", "bin", "agy.exe"))
	}
	if lookedUp, err := exec.LookPath("agy.exe"); err == nil && strings.TrimSpace(lookedUp) != "" {
		add(lookedUp)
	}
	return out
}

// CodexBinaryCandidates returns ordered, deduplicated candidate paths for codex.exe.
func CodexBinaryCandidates() []string {
	seen := make(map[string]struct{})
	var out []string

	if override := strings.TrimSpace(os.Getenv("CODEX_CLI_PATH")); override != "" {
		appendUniqueWindowsPath(&out, seen, override)
	}

	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	home := userHomeDir()

	if localAppData != "" {
		appendSortedGlob(&out, seen, filepath.Join(localAppData, "OpenAI", "Codex", "bin", "*", "codex.exe"))
	}

	var codexHomes []string
	if envHome := strings.TrimSpace(os.Getenv("CODEX_HOME")); envHome != "" {
		codexHomes = append(codexHomes, envHome)
	}
	if home != "" {
		codexHomes = append(codexHomes, filepath.Join(home, ".codex"))
	}
	for _, ch := range codexHomes {
		appendSortedGlob(&out, seen, filepath.Join(
			ch, "packages", "app-server-daemon", "releases",
			"*-x86_64-pc-windows-msvc", "bin", "codex.exe",
		))
	}

	const pkgDir = "codex-win32-x64"
	const targetTriple = "x86_64-pc-windows-msvc"

	appendNodePrefix := func(prefix string, useGlob bool) {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			return
		}
		candidates := []string{
			filepath.Join(prefix, "node_modules", "@openai", "codex", "node_modules", "@openai", pkgDir, "vendor", targetTriple, "codex", "codex.exe"),
			filepath.Join(prefix, "node_modules", "@openai", pkgDir, "vendor", targetTriple, "codex", "codex.exe"),
			filepath.Join(prefix, "node_modules", "@openai", "codex", "vendor", targetTriple, "codex", "codex.exe"),
		}
		for _, c := range candidates {
			if useGlob {
				appendSortedGlob(&out, seen, c)
			} else {
				appendExistingWindowsFile(&out, seen, c)
			}
		}
	}

	if appData != "" {
		appendNodePrefix(filepath.Join(appData, "npm"), false)
	}
	if localAppData != "" {
		pnpmGlobal := filepath.Join(localAppData, "pnpm", "global", "*")
		appendNodePrefix(pnpmGlobal, true)
		appendSortedGlob(&out, seen, filepath.Join(
			pnpmGlobal, "node_modules", ".pnpm", "@openai+"+pkgDir+"@*",
			"node_modules", "@openai", pkgDir, "vendor", targetTriple, "codex", "codex.exe",
		))
		appendNodePrefix(filepath.Join(localAppData, "fnm", "node-versions", "*", "installation"), true)
	}
	if appData != "" {
		appendNodePrefix(filepath.Join(appData, "fnm", "node-versions", "*", "installation"), true)
		appendNodePrefix(filepath.Join(appData, "nvm", "*"), true)
	}
	if localAppData != "" {
		voltaDir := filepath.Join(localAppData, "Volta", "tools", "image", "packages", "@openai", "codex")
		appendNodePrefix(voltaDir, false)
		appendNodePrefix(filepath.Join(voltaDir, "lib"), false)
	}
	if home != "" {
		appendNodePrefix(filepath.Join(home, ".bun", "install", "global"), false)
		appendExistingWindowsFile(&out, seen, filepath.Join(home, ".codex", "plugins", ".plugin-appserver", "codex.exe"))
		appendExistingWindowsFile(&out, seen, filepath.Join(home, ".cargo", "bin", "codex.exe"))

		editorDirs := []string{".vscode", ".vscode-insiders", ".cursor", ".antigravity", ".windsurf"}
		var extMatches []string
		for _, ed := range editorDirs {
			pattern := filepath.Join(home, ed, "extensions", "openai.chatgpt-*", "bin", "windows-x86_64", "codex.exe")
			if matches, err := filepath.Glob(pattern); err == nil {
				extMatches = append(extMatches, matches...)
			}
		}
		for _, m := range sortExistingFilesNewestFirst(extMatches) {
			appendUniqueWindowsPath(&out, seen, m)
		}
	}

	return out
}

// CodexMSIXPackage queries the current user's AppModel repository registry for OpenAI.Codex.
func CodexMSIXPackage() CodexMSIXPackageInfo {
	const regPath = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	key, err := registry.OpenKey(registry.CURRENT_USER, regPath, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return CodexMSIXPackageInfo{}
	}
	defer key.Close()

	names, err := key.ReadSubKeyNames(-1)
	if err != nil || len(names) == 0 {
		return CodexMSIXPackageInfo{}
	}

	type candidate struct {
		info      CodexMSIXPackageInfo
		archMatch bool
		modTime   time.Time
	}
	var candidates []candidate

	for _, name := range names {
		lower := strings.ToLower(strings.TrimSpace(name))
		if !strings.HasPrefix(lower, "openai.codex_") {
			continue
		}
		if strings.Contains(lower, "_arm64__") {
			continue
		}
		sub, err := registry.OpenKey(key, name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		rootDir, _, err := sub.GetStringValue("PackageRootFolder")
		_ = sub.Close()
		rootDir = strings.TrimSpace(rootDir)
		if err != nil || rootDir == "" {
			continue
		}
		codexExe := filepath.Join(rootDir, "app", "resources", "codex.exe")
		info, err := os.Stat(codexExe)
		if err != nil || info.IsDir() {
			continue
		}
		candidates = append(candidates, candidate{
			info: CodexMSIXPackageInfo{
				PackageFullName: name,
				PackageRootDir:  CleanAbs(rootDir),
				CodexExePath:    CleanAbs(codexExe),
			},
			archMatch: strings.Contains(lower, "_x64__"),
			modTime:   info.ModTime(),
		})
	}

	if len(candidates) == 0 {
		return CodexMSIXPackageInfo{}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].archMatch != candidates[j].archMatch {
			return candidates[i].archMatch
		}
		if candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].info.PackageFullName > candidates[j].info.PackageFullName
		}
		return candidates[i].modTime.After(candidates[j].modTime)
	})

	return candidates[0].info
}

// CodexStagedBinCacheDir returns the cache directory for staged Codex binaries.
func CodexStagedBinCacheDir() string {
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return CleanAbs(filepath.Join(localAppData, "switchacc", "cache", "codex_bin"))
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cacheDir) != "" {
		return CleanAbs(filepath.Join(strings.TrimSpace(cacheDir), "switchacc", "cache", "codex_bin"))
	}
	return CleanAbs(filepath.Join(os.TempDir(), "switchacc", "cache", "codex_bin"))
}

// UpdaterStagingBaseDir returns the base directory for updater staging.
func UpdaterStagingBaseDir() string {
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return CleanAbs(localAppData)
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cacheDir) != "" {
		return CleanAbs(cacheDir)
	}
	return CleanAbs(os.TempDir())
}

// DesktopDirForHome returns the Windows Desktop folder via KnownFolderPath, falling back to home\Desktop.
func DesktopDirForHome(home string) string {
	if desktop, err := windows.Token(0).KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil {
		if trimmed := strings.TrimSpace(desktop); trimmed != "" {
			return trimmed
		}
	}
	trimmedHome := strings.TrimSpace(home)
	if trimmedHome == "" {
		return ""
	}
	return filepath.Join(trimmedHome, "Desktop")
}

// CeoKitBinaryPath returns <installRoot>\bin\ceo-kit.exe.
func CeoKitBinaryPath(installRoot string) string {
	root := CleanAbs(installRoot)
	if root == "" {
		return ""
	}
	return filepath.Join(root, "bin", "ceo-kit.exe")
}

// CodexBrokerCacheDir returns the cache directory for staged codex-broker binaries.
func CodexBrokerCacheDir() string {
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return CleanAbs(filepath.Join(localAppData, "switchacc", "codex_broker"))
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cacheDir) != "" {
		return CleanAbs(filepath.Join(strings.TrimSpace(cacheDir), "switchacc", "codex_broker"))
	}
	return CleanAbs(filepath.Join(os.TempDir(), "switchacc", "codex_broker"))
}

// CodexBrokerBinaryPath returns <installRoot>\bin\codex-broker.exe.
func CodexBrokerBinaryPath(installRoot string) string {
	root := CleanAbs(installRoot)
	if root == "" {
		return ""
	}
	return filepath.Join(root, "bin", "codex-broker.exe")
}

// CodexMSIXAliasCandidates returns WindowsApps execution alias paths for OpenAI.Codex.
func CodexMSIXAliasCandidates() []string {
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" {
		home := userHomeDir()
		if home == "" {
			return nil
		}
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	windowsApps := filepath.Join(localAppData, "Microsoft", "WindowsApps")
	return []string{
		CleanAbs(filepath.Join(windowsApps, "OpenAI.Codex_2p2nqsd0c76g0", "chatgpt-desktop.exe")),
		CleanAbs(filepath.Join(windowsApps, "chatgpt-desktop.exe")),
	}
}
