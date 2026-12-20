//go:build windows

// Reconstructed from Uninstall.exe (.text 0x1401b18a0..0x1401b9420)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"switchacc/internal/company/software_room/provision"
	"switchacc/internal/core/version"
	"switchacc/internal/platform/installstate"
	"switchacc/internal/platform/paths"

	"golang.org/x/sys/windows/registry"
)

const (
	defaultInstallRegKey     = `Software\switchacc\Install`
	defaultAppRegKey         = `Software\switchacc`
	defaultUninstallRegKey   = `Software\Microsoft\Windows\CurrentVersion\Uninstall\switchacc`
	legacyInstallRegKey      = `Software\AS_Auto_Switcher\Install`
	legacyAppRegKey          = `Software\AS_Auto_Switcher`
	legacyUninstallRegKey    = `Software\Microsoft\Windows\CurrentVersion\Uninstall\AS_Auto_Switcher`
	migrationMarkerFileName  = `.migrated_from_as_auto_switcher`
	legacyBackupFolderName   = `.legacy_backup_as_auto_switcher`
	legacyBackupMetaFileName = `.backup_meta`
)

// RequiredRelativeDirs returns the runtime directory tree provisioned under the install root.
func RequiredRelativeDirs() []string {
	return []string{
		filepath.Join("accounts_store", "antigravity", "discovered_accounts"),
		filepath.Join("accounts_store", "codex", ".runtime"),
		filepath.Join("accounts_store", "codex_reset_operations"),
		filepath.Join("logs", "quota_log"),
		filepath.Join("logs", "codex_quota_log"),
		filepath.Join("logs", "switch_timeline"),
		filepath.Join("logs", "active_threads_history"),
		"bin",
	}
}

// NormalizeMsiTargetDir trims quotes and whitespace and returns a clean absolute path.
func NormalizeMsiTargetDir(raw string) string {
	trimmed := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), `"`))
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	if abs, err := filepath.Abs(clean); err == nil {
		return abs
	}
	return clean
}

func retireInstalledEngineIfSafe(installRoot string) {
	root := NormalizeMsiTargetDir(installRoot)
	if root == "" || isRepositoryRoot(root) || !dirExists(root) {
		return
	}
	binDir := filepath.Join(root, "bin")
	if !dirExists(binDir) {
		return
	}
	_ = installstate.RetireEngineBinary(binDir, "ceo-kit.exe")
}

func retireLegacyCEOPluginEngineIfSafe(legacyRoot string) {
	root := NormalizeMsiTargetDir(legacyRoot)
	if root == "" || isRepositoryRoot(root) || !dirExists(root) {
		return
	}
	binDir := filepath.Join(root, "bin")
	if !dirExists(binDir) {
		return
	}
	_ = installstate.RetireEngineBinary(binDir, "ceo-plugin.exe")
}

// StopRunningApplication terminates running switchacc.exe / AS_Auto_Switcher.exe processes and retires running engine binaries.
func StopRunningApplication() {
	pidFilter := fmt.Sprintf("PID ne %d", os.Getpid())
	for _, img := range []string{"switchacc.exe", "AS_Auto_Switcher.exe"} {
		cmd := exec.Command("taskkill.exe", "/F", "/FI", pidFilter, "/IM", img)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
	}

	seen := make(map[string]struct{})
	for _, candidate := range []string{
		ReadRegisteredMsiInstallLocation(defaultInstallRegKey),
		paths.InstallRootDir(),
	} {
		norm := NormalizeMsiTargetDir(candidate)
		if norm == "" {
			continue
		}
		key := strings.ToLower(norm)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		retireInstalledEngineIfSafe(norm)
	}

	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		retireLegacyCEOPluginEngineIfSafe(filepath.Join(strings.TrimSpace(home), ".ceo-plugin"))
	}
	time.Sleep(400 * time.Millisecond)
}

func isRepositoryRoot(dir string) bool {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(trimmed, "go.mod")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(trimmed, ".git")); err != nil {
		return false
	}
	return true
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func resolveLegacyWindowsInstallRoot(targetRoot, legacyRegKey string) string {
	if strings.TrimSpace(legacyRegKey) != "" {
		if loc := NormalizeMsiTargetDir(ReadRegisteredMsiInstallLocation(legacyRegKey)); loc != "" {
			return loc
		}
	}
	norm := NormalizeMsiTargetDir(targetRoot)
	if norm == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(norm), "AS_Auto_Switcher")
}

func computeFileSHA256(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyDirNonOverwriting(srcDir, dstDir string) (map[string]string, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("source path %s is not a directory", srcDir)
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}

	copied := make(map[string]string)
	err = filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		dst := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if dstInfo, statErr := os.Stat(dst); statErr == nil {
			if dstInfo.IsDir() {
				return fmt.Errorf("destination path %s is a directory, cannot migrate file %s", dst, p)
			}
			// Non-overwriting: preserve existing file at destination.
			return nil
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		sum, err := copySingleFileVerified(p, dst)
		if err != nil {
			return err
		}
		copied[rel] = sum
		return nil
	})
	return copied, err
}

func copySingleFileVerified(srcPath, dstPath string) (string, error) {
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return "", err
	}
	src, err := os.OpenFile(srcPath, os.O_RDONLY, 0)
	if err != nil {
		return "", err
	}
	defer src.Close()

	dstDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dstDir, ".tcs_migrate_*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), src)
	if err != nil {
		return "", err
	}
	if n != srcInfo.Size() {
		return "", fmt.Errorf("short copy for %s: wrote %d of %d bytes", srcPath, n, srcInfo.Size())
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	expected := hex.EncodeToString(h.Sum(nil))
	actual, err := computeFileSHA256(tmpPath)
	if err != nil {
		return "", fmt.Errorf("re-read SHA-256 failed for %s: %w", tmpPath, err)
	}
	if actual != expected {
		return "", fmt.Errorf("SHA-256 mismatch for %s -> %s: expected %s, got %s", srcPath, dstPath, expected, actual)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", err
	}
	cleanupTmp = false
	return expected, nil
}

func verifyMigratedDirSHA256(srcDir, dstDir string, expectedHashes map[string]string) error {
	info, err := os.Stat(srcDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("source path %s is not a directory", srcDir)
	}

	err = filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dstDir, rel)
		dstInfo, statErr := os.Stat(dst)
		if statErr != nil {
			return fmt.Errorf("migrated file missing at %s: %w", dst, statErr)
		}
		if dstInfo.IsDir() {
			return fmt.Errorf("migrated destination %s is a directory instead of regular file", dst)
		}
		if exp, ok := expectedHashes[rel]; ok {
			got, err := computeFileSHA256(dst)
			if err != nil {
				return fmt.Errorf("failed computing SHA-256 for %s: %w", dst, err)
			}
			if got != exp {
				return fmt.Errorf("post-copy SHA-256 mismatch at %s: expected %s, got %s", dst, exp, got)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	for rel, exp := range expectedHashes {
		dst := filepath.Join(dstDir, rel)
		got, err := computeFileSHA256(dst)
		if err != nil {
			return fmt.Errorf("failed verifying expected file %s: %w", dst, err)
		}
		if got != exp {
			return fmt.Errorf("post-copy SHA-256 mismatch at %s: expected %s, got %s", dst, exp, got)
		}
	}
	return nil
}

func writeLegacyBackupMetaAtomically(backupDir, ver string) error {
	v := strings.TrimSpace(ver)
	if v == "" {
		v = version.Version
	}
	metaPath := filepath.Join(backupDir, legacyBackupMetaFileName)
	content := fmt.Sprintf("migrated_version=%s\nmigrated_at=%s\n", v, time.Now().Format(time.RFC3339))
	return writeBinaryAtomically(metaPath, []byte(content))
}

func writeMigrationMarkerAtomically(markerPath string) error {
	content := fmt.Sprintf("migrated_at=%s\n", time.Now().Format(time.RFC3339))
	return writeBinaryAtomically(markerPath, []byte(content))
}

// MigrateLegacyWindowsInstallWithVersion migrates accounts_store and logs from a legacy AS_Auto_Switcher install.
func MigrateLegacyWindowsInstallWithVersion(targetRoot, legacyRoot, ver string) error {
	normTarget := NormalizeMsiTargetDir(targetRoot)
	if normTarget == "" || isRepositoryRoot(normTarget) {
		return nil
	}
	markerPath := filepath.Join(normTarget, migrationMarkerFileName)
	if fileExists(markerPath) {
		return nil
	}

	normLegacy := NormalizeMsiTargetDir(legacyRoot)
	if normLegacy == "" || strings.EqualFold(filepath.Clean(normLegacy), filepath.Clean(normTarget)) || isRepositoryRoot(normLegacy) {
		return nil
	}

	legacyAccounts := filepath.Join(normLegacy, "accounts_store")
	legacyLogs := filepath.Join(normLegacy, "logs")
	if !dirExists(legacyAccounts) && !dirExists(legacyLogs) {
		return nil
	}

	subdirs := []string{"accounts_store", "logs"}
	for _, sub := range subdirs {
		src := filepath.Join(normLegacy, sub)
		if !dirExists(src) {
			continue
		}
		dst := filepath.Join(normTarget, sub)
		copied, err := copyDirNonOverwriting(src, dst)
		if err != nil {
			return fmt.Errorf("live:%s copy failed: %w", sub, err)
		}
		if err := verifyMigratedDirSHA256(src, dst, copied); err != nil {
			return fmt.Errorf("live:%s verify failed: %w", sub, err)
		}
	}

	backupBase := paths.LegacyDataBackupDir(normTarget)
	if backupBase != "" {
		backupDir := filepath.Join(backupBase, legacyBackupFolderName)
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			return fmt.Errorf("create legacy backup dir: %w", err)
		}
		for _, sub := range subdirs {
			src := filepath.Join(normLegacy, sub)
			if !dirExists(src) {
				continue
			}
			dst := filepath.Join(backupDir, sub)
			copied, err := copyDirNonOverwriting(src, dst)
			if err != nil {
				return fmt.Errorf("backup:%s copy failed: %w", sub, err)
			}
			if err := verifyMigratedDirSHA256(src, dst, copied); err != nil {
				return fmt.Errorf("backup:%s verify failed: %w", sub, err)
			}
		}
		if err := writeLegacyBackupMetaAtomically(backupDir, ver); err != nil {
			return fmt.Errorf("write legacy backup meta: %w", err)
		}
	}

	if err := writeMigrationMarkerAtomically(markerPath); err != nil {
		return fmt.Errorf("write migration marker: %w", err)
	}

	_ = os.RemoveAll(legacyAccounts)
	_ = os.RemoveAll(legacyLogs)
	_ = os.RemoveAll(filepath.Join(normLegacy, "bin"))
	_ = os.Remove(filepath.Join(normLegacy, "LICENSE"))
	_ = os.Remove(normLegacy)
	return nil
}

func cleanupLegacyRegistryKeys(installKey, appKey, uninstallKey string) {
	if k := strings.TrimSpace(installKey); k != "" {
		_ = registry.DeleteKey(registry.CURRENT_USER, k)
	}
	if k := strings.TrimSpace(appKey); k != "" {
		_ = registry.DeleteKey(registry.CURRENT_USER, k+`\Components`)
		_ = registry.DeleteKey(registry.CURRENT_USER, k)
	}
	if k := strings.TrimSpace(uninstallKey); k != "" {
		_ = UnregisterWindowsUninstaller(k)
	}
}

func runProvisionPostInstallNonFatal(installRoot, desktopDir string) {
	root := strings.TrimSpace(installRoot)
	var out bytes.Buffer
	err := provision.InstallOrSync(context.Background(), provision.Options{
		InstallRoot: root,
		DesktopDir:  strings.TrimSpace(desktopDir),
		BinPath:     filepath.Join(root, "bin", "ceo-kit.exe"),
		Out:         &out,
	})
	if err != nil {
		home, _ := os.UserHomeDir()
		provision.AppendDiagnosticLogWithHome(root, home, "msi-post-install", out.String(), err)
		_, _ = fmt.Fprintf(os.Stderr, "warning: ceo-kit post-install provisioning reported issues (non-fatal): %v\n", err)
	}
}

// ProvisionInstallDirectories creates all required runtime subdirectories under targetDir.
func ProvisionInstallDirectories(targetDir string) error {
	if isRepositoryRoot(targetDir) {
		return fmt.Errorf("refusing to provision source repository root: %s", targetDir)
	}
	for _, rel := range RequiredRelativeDirs() {
		dir := filepath.Join(targetDir, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	return nil
}

// RunMsiPostInstall provisions directories, migrates legacy AS_Auto_Switcher installs, registers metadata, and provisions ceo-kit.
func RunMsiPostInstall(targetDir, desktopDir, productCode string, uiLevel int) error {
	root := NormalizeMsiTargetDir(targetDir)
	if root == "" {
		root = paths.InstallRootDir()
	}
	if err := ProvisionInstallDirectories(root); err != nil {
		return err
	}

	markerPath := filepath.Join(root, migrationMarkerFileName)
	if !fileExists(markerPath) {
		legacyRoot := resolveLegacyWindowsInstallRoot(root, legacyInstallRegKey)
		if err := MigrateLegacyWindowsInstallWithVersion(root, legacyRoot, version.Version); err != nil {
			return err
		}
		if !fileExists(markerPath) {
			_ = writeMigrationMarkerAtomically(markerPath)
		}
	}

	desk := strings.TrimSpace(desktopDir)
	if desk == "" {
		desk = paths.DesktopDir()
	}
	if desk != "" {
		_ = os.Remove(filepath.Join(desk, "AS Auto Switcher.lnk"))
	}

	cleanupLegacyRegistryKeys(legacyInstallRegKey, legacyAppRegKey, legacyUninstallRegKey)
	_ = UnregisterWindowsUninstaller(defaultUninstallRegKey)

	k, _, err := registry.CreateKey(registry.CURRENT_USER, defaultInstallRegKey, registry.ALL_ACCESS)
	if err != nil {
		return fmt.Errorf("create install registry key: %w", err)
	}
	defer k.Close()

	_ = k.SetStringValue("InstallLocation", root)
	if pc := strings.TrimSpace(productCode); pc != "" {
		_ = k.SetStringValue("ProductCode", pc)
	}
	_ = k.SetStringValue("Version", version.Version)

	runProvisionPostInstallNonFatal(root, desk)

	if uiLevel > 0 && uiLevel <= 2 {
		if err := LaunchInstalledApplication(root); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "warning: silent legacy relaunch failed: %v\n", err)
		}
	}
	return nil
}

// ReadRegisteredMsiProductCode reads the ProductCode string value from regKey under HKCU.
func ReadRegisteredMsiProductCode(regKey string) string {
	keyPath := strings.TrimSpace(regKey)
	if keyPath == "" {
		keyPath = defaultInstallRegKey
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue("ProductCode")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(val)
}

// ReadRegisteredMsiInstallLocation reads the normalized InstallLocation string value from regKey under HKCU.
func ReadRegisteredMsiInstallLocation(regKey string) string {
	keyPath := strings.TrimSpace(regKey)
	if keyPath == "" {
		keyPath = defaultInstallRegKey
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue("InstallLocation")
	if err != nil {
		return ""
	}
	return NormalizeMsiTargetDir(val)
}

// RunMsiUninstallPurge cleans up application files, shortcuts, caches, and registry keys.
func RunMsiUninstallPurge(targetDir, desktopDir, installRegKey, appRegKey, uninstallRegKey string) (string, error) {
	if strings.TrimSpace(installRegKey) == "" {
		installRegKey = defaultInstallRegKey
	}
	if strings.TrimSpace(appRegKey) == "" {
		appRegKey = defaultAppRegKey
	}
	if strings.TrimSpace(uninstallRegKey) == "" {
		uninstallRegKey = defaultUninstallRegKey
	}

	root := NormalizeMsiTargetDir(targetDir)
	if root == "" {
		root = ReadRegisteredMsiInstallLocation(installRegKey)
	}
	if root == "" {
		root = ResolveUninstallRoot("", uninstallRegKey)
	}

	if err := RunUninstaller(root, desktopDir, uninstallRegKey); err != nil {
		return root, err
	}

	if cacheDir := strings.TrimSpace(paths.CodexBrokerCacheDir()); cacheDir != "" && !isRepositoryRoot(cacheDir) {
		_ = os.RemoveAll(cacheDir)
	}

	_ = registry.DeleteKey(registry.CURRENT_USER, installRegKey)
	_ = registry.DeleteKey(registry.CURRENT_USER, appRegKey+`\Components`)
	_ = registry.DeleteKey(registry.CURRENT_USER, appRegKey)
	return root, nil
}

// LaunchInstalledApplication starts switchacc.exe from the installed location.
func LaunchInstalledApplication(targetDir string) error {
	root := NormalizeMsiTargetDir(targetDir)
	if root == "" {
		root = ReadRegisteredMsiInstallLocation(defaultInstallRegKey)
	}
	if root == "" {
		root = paths.InstallRootDir()
	}
	exePath := filepath.Join(root, "bin", "switchacc.exe")
	if _, err := os.Stat(exePath); err != nil {
		return err
	}
	cmd := exec.Command(exePath)
	return cmd.Start()
}

// TriggerMsiUninstall runs msiexec.exe /x <productCode> (/qn or /qb) /norestart.
func TriggerMsiUninstall(productCode string, silent bool) error {
	code := strings.TrimSpace(productCode)
	if code == "" {
		return errors.New("empty MSI ProductCode")
	}
	uiFlag := "/qb"
	if silent {
		uiFlag = "/qn"
	}
	cmd := exec.Command("msiexec.exe", "/x", code, uiFlag, "/norestart")
	return cmd.Run()
}

func writeBinaryAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create dir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".switchacc_setup_*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanupTmp = false
	return nil
}

// UnregisterWindowsUninstaller deletes the HKCU Uninstall registry key.
func UnregisterWindowsUninstaller(regKey string) error {
	keyPath := strings.TrimSpace(regKey)
	if keyPath == "" {
		keyPath = defaultUninstallRegKey
	}
	err := registry.DeleteKey(registry.CURRENT_USER, keyPath)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("delete uninstall registry key %s: %w", keyPath, err)
	}
	return nil
}

// ResolveUninstallRoot determines the installation root directory for uninstallation.
func ResolveUninstallRoot(targetDir, uninstallRegKey string) string {
	if norm := NormalizeMsiTargetDir(targetDir); norm != "" && !isRepositoryRoot(norm) {
		return norm
	}

	if kPath := strings.TrimSpace(uninstallRegKey); kPath != "" {
		if k, err := registry.OpenKey(registry.CURRENT_USER, kPath, registry.QUERY_VALUE); err == nil {
			val, _, gErr := k.GetStringValue("InstallLocation")
			_ = k.Close()
			if gErr == nil {
				if norm := NormalizeMsiTargetDir(val); norm != "" && !isRepositoryRoot(norm) {
					return norm
				}
			}
		}
	}

	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		dir := filepath.Dir(exe)
		if strings.EqualFold(filepath.Base(dir), "bin") {
			dir = filepath.Dir(dir)
		}
		if strings.EqualFold(filepath.Base(dir), "switchacc") && !isRepositoryRoot(dir) {
			return dir
		}
	}

	if loc := ReadRegisteredMsiInstallLocation(defaultInstallRegKey); loc != "" && !isRepositoryRoot(loc) {
		return loc
	}

	if k, err := registry.OpenKey(registry.CURRENT_USER, defaultUninstallRegKey, registry.QUERY_VALUE); err == nil {
		val, _, gErr := k.GetStringValue("InstallLocation")
		_ = k.Close()
		if gErr == nil {
			if norm := NormalizeMsiTargetDir(val); norm != "" && !isRepositoryRoot(norm) {
				return norm
			}
		}
	}

	return paths.InstallRootDir()
}

// ValidateSafeUninstallRoot ensures root is a valid, non-repository switchacc installation directory.
func ValidateSafeUninstallRoot(root string) error {
	clean := filepath.Clean(strings.TrimSpace(root))
	if clean == "" || clean == "." {
		return errors.New("empty uninstall root")
	}
	parent := filepath.Dir(clean)
	if parent == clean || filepath.Dir(parent) == parent {
		return fmt.Errorf("refusing to remove root or top-level directory: %s", clean)
	}
	if isRepositoryRoot(clean) {
		return fmt.Errorf("refusing to remove source repository root: %s", clean)
	}
	if strings.EqualFold(filepath.Base(clean), "switchacc") {
		return nil
	}
	if _, err := os.Stat(filepath.Join(clean, "bin", "switchacc.exe")); err == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(clean, "accounts_store")); err == nil {
		return nil
	}
	return fmt.Errorf("refusing to remove unrecognized directory: %s", clean)
}

// ScheduleDeferredDirRemoval launches a hidden PowerShell process to remove dir after this process exits.
func ScheduleDeferredDirRemoval(dir string) error {
	if err := ValidateSafeUninstallRoot(dir); err != nil {
		return err
	}
	escaped := strings.ReplaceAll(dir, "'", "''")
	script := fmt.Sprintf("Start-Sleep -Milliseconds 800; Remove-Item -LiteralPath '%s' -Recurse -Force -ErrorAction SilentlyContinue", escaped)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// RunUninstaller stops processes, removes shortcuts, unprovisions ceo-kit, and removes application files.
func RunUninstaller(targetDir, desktopDir, uninstallRegKey string) error {
	if strings.TrimSpace(uninstallRegKey) == "" {
		uninstallRegKey = defaultUninstallRegKey
	}
	root := ResolveUninstallRoot(targetDir, uninstallRegKey)
	absRoot, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return fmt.Errorf("resolve uninstall root: %w", err)
	}
	if err := ValidateSafeUninstallRoot(absRoot); err != nil {
		return err
	}

	StopRunningApplication()

	desk := strings.TrimSpace(desktopDir)
	if desk == "" {
		desk = paths.DesktopDir()
	}
	if desk != "" {
		_ = os.Remove(filepath.Join(desk, "switchacc.lnk"))
		_ = os.Remove(filepath.Join(desk, "AS Auto Switcher.lnk"))
	}

	if err := provision.Uninstall(context.Background(), provision.Options{
		InstallRoot: absRoot,
		DesktopDir:  desk,
		BinPath:     filepath.Join(absRoot, "bin", "ceo-kit.exe"),
	}); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "warning: provision uninstall cleanup: %v\n", err)
	}

	_ = UnregisterWindowsUninstaller(uninstallRegKey)

	binDir := filepath.Join(absRoot, "bin")
	installstate.PruneRetiredEngines(binDir)
	_ = os.Remove(filepath.Join(binDir, "ceo-kit.exe"))
	_ = os.Remove(filepath.Join(binDir, "codex-broker.exe"))

	if entries, err := os.ReadDir(binDir); err == nil {
		prefix := strings.ToLower("ceo-kit.exe")
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			lower := strings.ToLower(entry.Name())
			if strings.HasPrefix(lower, prefix+".") && strings.HasSuffix(lower, ".old") {
				_ = os.Remove(filepath.Join(binDir, entry.Name()))
			}
		}
	}

	_ = os.RemoveAll(filepath.Join(absRoot, "accounts_store"))
	_ = os.RemoveAll(filepath.Join(absRoot, "logs"))
	_ = os.Remove(filepath.Join(binDir, "opengl32.dll"))
	_ = os.Remove(filepath.Join(binDir, "opengl32.dll.old"))
	_ = os.Remove(filepath.Join(binDir, ".mesa_swgl_active"))
	_ = os.RemoveAll(filepath.Join(binDir, "mesa"))
	_ = os.Remove(filepath.Join(binDir, "switchacc.exe"))
	_ = os.RemoveAll(absRoot)

	if _, err := os.Stat(absRoot); err == nil {
		_ = ScheduleDeferredDirRemoval(absRoot)
	}
	return nil
}
