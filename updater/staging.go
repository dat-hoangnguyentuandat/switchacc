// Reconstructed from switchacc.exe (.text 0x140b9c080..0x140ba37c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/core/storage"
	"switchacc/internal/core/version"
	"switchacc/internal/platform/paths"
)

const (
	maxTarEntryBytes     int64 = 256 << 20
	maxTarSymlinkDepth         = 32
	staleHelperAgeCutoff       = 10 * time.Minute

	legacyAssetNamePrefix = "AS_Auto_Switcher_"
)

var (
	ole2MSIMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	gzipMagic    = []byte{0x1F, 0x8B}
)

type StageRequest struct {
	Mode            InstallMode
	TargetVersion   string
	TargetOS        string
	TargetArch      string
	ExecutablePath  string
	LocalAppDataDir string
	Asset           GitHubAsset
	ExpectedSHA256  string
	MinSize         int64
	OnVerifying     func()
}

type StageResult struct {
	Paths       StagingPaths
	ReusedCache bool
}

type rootCleanup struct {
	root               string
	legacyOldToken     string
	newPrefix          string
	legacyNewPrefix    string
	canonicalNewPrefix string
}

func ComputeFileSHA256(filePath string) (string, error) {
	f, err := os.Open(filePath)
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

func VerifyFileSHA256(filePath, expectedHex string) error {
	expected := strings.ToLower(strings.TrimSpace(expectedHex))
	if !isValidSHA256Hex(expected) {
		return fmt.Errorf("%w: invalid expected SHA-256 %q", ErrChecksumMismatch, expectedHex)
	}
	actual, err := ComputeFileSHA256(filePath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrChecksumMismatch, err)
	}
	if actual != expected {
		return fmt.Errorf("%w: got %s, expected %s", ErrChecksumMismatch, actual, expected)
	}
	return nil
}

func hasWindowsDrivePrefix(p string) bool {
	return len(p) >= 2 && p[1] == ':' && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z'))
}

func sanitizeTarEntryPath(rawName string) (string, error) {
	if rawName == "" || strings.IndexRune(rawName, 0) >= 0 {
		return "", fmt.Errorf("%w: empty or NUL tar entry path", ErrInvalidBinaryHeader)
	}
	s := strings.ReplaceAll(rawName, `\`, "/")
	if hasWindowsDrivePrefix(s) {
		return "", fmt.Errorf("%w: drive-qualified tar entry path %q rejected", ErrInvalidBinaryHeader, rawName)
	}
	if strings.HasPrefix(s, "/") {
		return "", fmt.Errorf("%w: absolute tar entry path %q rejected", ErrInvalidBinaryHeader, rawName)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: unsafe traversal tar entry path %q rejected", ErrInvalidBinaryHeader, rawName)
		}
	}
	cleaned := path.Clean(s)
	if cleaned == "." {
		return ".", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: unsafe traversal tar entry path %q rejected", ErrInvalidBinaryHeader, rawName)
	}
	return cleaned, nil
}

func tarPathAncestors(cleanPath string) []string {
	if cleanPath == "" || cleanPath == "." {
		return nil
	}
	parts := strings.Split(cleanPath, "/")
	if len(parts) <= 1 {
		return nil
	}
	ancestors := make([]string, 0, len(parts)-1)
	for i := 1; i < len(parts); i++ {
		ancestors = append(ancestors, strings.Join(parts[:i], "/"))
	}
	return ancestors
}

func isSafeTarLinkTarget(entryPath, linkTarget string) bool {
	trimmed := strings.TrimSpace(linkTarget)
	if trimmed == "" || strings.IndexRune(trimmed, 0) >= 0 {
		return false
	}
	s := strings.ReplaceAll(trimmed, `\`, "/")
	if hasWindowsDrivePrefix(s) || strings.HasPrefix(s, "/") {
		return false
	}
	baseDir := path.Dir(entryPath)
	if baseDir == "." {
		baseDir = ""
	}
	joined := path.Clean(path.Join(baseDir, s))
	if joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return false
	}
	return true
}

func verifyTarSymlinkGraph(symlinks map[string]string) error {
	for startPath := range symlinks {
		queue := strings.Split(startPath, "/")
		resolved := make([]string, 0, len(queue))
		steps := 0
		for len(queue) > 0 {
			seg := queue[0]
			queue = queue[1:]
			if seg == "" || seg == "." {
				continue
			}
			if seg == ".." {
				if len(resolved) == 0 {
					return fmt.Errorf("%w: symlink %q resolves outside archive root", ErrInvalidBinaryHeader, startPath)
				}
				resolved = resolved[:len(resolved)-1]
				continue
			}
			cand := seg
			if len(resolved) > 0 {
				cand = strings.Join(resolved, "/") + "/" + seg
			}
			if target, isLink := symlinks[cand]; isLink {
				steps++
				if steps > maxTarSymlinkDepth {
					return fmt.Errorf("%w: symlink loop or excessive chain detected at %q", ErrInvalidBinaryHeader, startPath)
				}
				normTarget := strings.ReplaceAll(strings.TrimSpace(target), `\`, "/")
				if normTarget == "" || strings.IndexRune(normTarget, 0) >= 0 || hasWindowsDrivePrefix(normTarget) || strings.HasPrefix(normTarget, "/") {
					return fmt.Errorf("%w: unsafe symlink target %q for %q", ErrInvalidBinaryHeader, target, cand)
				}
				targetParts := strings.Split(normTarget, "/")
				nextQueue := make([]string, 0, len(targetParts)+len(queue))
				nextQueue = append(nextQueue, targetParts...)
				nextQueue = append(nextQueue, queue...)
				queue = nextQueue
				continue
			}
			resolved = append(resolved, seg)
		}
	}
	return nil
}

func VerifyBinaryHeader(mode InstallMode, filePath string, minSize int64) error {
	switch mode {
	case InstallModeMSI:
		return verifyMSIHeader(filePath, minSize)
	case InstallModeMacArchive, InstallModeLinuxArchive:
		return verifyArchiveHeader(mode, filePath, minSize)
	default:
		return fmt.Errorf("%w: binary header verification is only supported for MSI and archive installs (got %q)", ErrUnsupportedPlatform, mode)
	}
}

func verifyMSIHeader(filePath string, minSize int64) error {
	if minSize <= 0 {
		minSize = DefaultMinMSISize
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidBinaryHeader, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidBinaryHeader, err)
	}
	if info.Size() < minSize {
		return fmt.Errorf("%w: MSI size %d < minimum %d bytes", ErrInvalidBinaryHeader, info.Size(), minSize)
	}
	var hdr [8]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return fmt.Errorf("%w: read MSI header: %v", ErrInvalidBinaryHeader, err)
	}
	if !bytes.Equal(hdr[:], ole2MSIMagic) {
		return fmt.Errorf("%w: invalid OLE2 MSI header %x", ErrInvalidBinaryHeader, hdr[:])
	}
	return nil
}

func verifyArchiveHeader(mode InstallMode, filePath string, minSize int64) error {
	if minSize <= 0 {
		minSize = DefaultMinArchiveSize
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidBinaryHeader, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidBinaryHeader, err)
	}
	if info.Size() < minSize {
		return fmt.Errorf("%w: archive size %d < minimum %d bytes", ErrInvalidBinaryHeader, info.Size(), minSize)
	}
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("%w: read gzip header: %v", ErrInvalidBinaryHeader, err)
	}
	if !bytes.Equal(magic[:], gzipMagic) {
		return fmt.Errorf("%w: invalid gzip magic %x", ErrInvalidBinaryHeader, magic[:])
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("%w: rewind archive: %v", ErrInvalidBinaryHeader, err)
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%w: open gzip stream: %v", ErrInvalidBinaryHeader, err)
	}
	defer gz.Close()

	expectedExe := "bin/switchacc"
	if mode == InstallModeMacArchive {
		expectedExe = "switchacc.app/Contents/MacOS/switchacc"
	}

	tr := tar.NewReader(gz)
	entryCount := 0
	foundExpectedExe := false
	seenEntries := make(map[string]byte)
	symlinks := make(map[string]string)
	ancestorDirs := make(map[string]struct{})

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: corrupt tar stream: %v", ErrInvalidBinaryHeader, err)
		}
		entryCount++
		cleanPath, err := sanitizeTarEntryPath(hdr.Name)
		if err != nil {
			return err
		}
		if cleanPath == "." {
			if hdr.Typeflag != tar.TypeDir {
				return fmt.Errorf("%w: non-directory root entry %q rejected", ErrInvalidBinaryHeader, hdr.Name)
			}
			continue
		}
		if strings.EqualFold(cleanPath, expectedExe) && cleanPath != expectedExe {
			return fmt.Errorf("%w: case-colliding tar entry %q conflicts with expected executable %q", ErrInvalidBinaryHeader, cleanPath, expectedExe)
		}
		for _, anc := range tarPathAncestors(cleanPath) {
			if _, isSym := symlinks[anc]; isSym {
				return fmt.Errorf("%w: tar entry %q traverses symlink ancestor %q", ErrInvalidBinaryHeader, cleanPath, anc)
			}
			if prevType, ok := seenEntries[anc]; ok && prevType != tar.TypeDir {
				return fmt.Errorf("%w: tar entry %q traverses non-directory ancestor %q", ErrInvalidBinaryHeader, cleanPath, anc)
			}
			ancestorDirs[anc] = struct{}{}
		}
		if prevType, exists := seenEntries[cleanPath]; exists {
			if !(prevType == tar.TypeDir && hdr.Typeflag == tar.TypeDir) {
				return fmt.Errorf("%w: conflicting or duplicate tar entry %q rejected", ErrInvalidBinaryHeader, cleanPath)
			}
		}
		if _, isAnc := ancestorDirs[cleanPath]; isAnc && hdr.Typeflag != tar.TypeDir {
			return fmt.Errorf("%w: tar entry %q collides with existing ancestor directory", ErrInvalidBinaryHeader, cleanPath)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if cleanPath == expectedExe {
				return fmt.Errorf("%w: expected executable %q cannot be a directory", ErrInvalidBinaryHeader, expectedExe)
			}
			seenEntries[cleanPath] = tar.TypeDir
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > maxTarEntryBytes {
				return fmt.Errorf("%w: tar entry %q exceeds size limit (%d bytes)", ErrInvalidBinaryHeader, cleanPath, hdr.Size)
			}
			if cleanPath == expectedExe {
				if hdr.Size <= 0 {
					return fmt.Errorf("%w: expected executable %q must be non-empty", ErrInvalidBinaryHeader, expectedExe)
				}
				foundExpectedExe = true
			}
			seenEntries[cleanPath] = tar.TypeReg
		case tar.TypeSymlink:
			if cleanPath == expectedExe {
				return fmt.Errorf("%w: expected executable %q cannot be a symlink", ErrInvalidBinaryHeader, expectedExe)
			}
			if !isSafeTarLinkTarget(cleanPath, hdr.Linkname) {
				return fmt.Errorf("%w: unsafe link target %q in entry %q", ErrInvalidBinaryHeader, hdr.Linkname, cleanPath)
			}
			seenEntries[cleanPath] = tar.TypeSymlink
			symlinks[cleanPath] = hdr.Linkname
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		default:
			return fmt.Errorf("%w: unsupported tar entry type %d for %q", ErrInvalidBinaryHeader, hdr.Typeflag, hdr.Name)
		}
	}

	if entryCount == 0 {
		return fmt.Errorf("%w: tar archive is empty", ErrInvalidBinaryHeader)
	}
	if err := verifyTarSymlinkGraph(symlinks); err != nil {
		return err
	}
	if !foundExpectedExe {
		return fmt.Errorf("%w: tar archive missing expected executable %q", ErrInvalidBinaryHeader, expectedExe)
	}
	return nil
}

func verifyStagedCandidate(mode InstallMode, filePath, expectedSHA256 string, minSize int64) error {
	if err := VerifyFileSHA256(filePath, expectedSHA256); err != nil {
		return err
	}
	return VerifyBinaryHeader(mode, filePath, minSize)
}

func CleanupStaleMSIStaging(stagingDir, keepFileName string) error {
	entries, err := os.ReadDir(stagingDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		lower := strings.ToLower(name)
		fullPath := filepath.Join(stagingDir, name)
		if entry.IsDir() {
			if strings.HasPrefix(lower, "prepare_extract_") {
				_ = os.RemoveAll(fullPath)
			}
			continue
		}
		if strings.HasSuffix(lower, ".download") {
			_ = os.Remove(fullPath)
			continue
		}
		isManagedPkg := (strings.HasPrefix(name, assetNamePrefix) || strings.HasPrefix(name, legacyAssetNamePrefix)) &&
			(strings.HasSuffix(lower, ".msi") || strings.HasSuffix(lower, archiveAssetSuffix))
		if isManagedPkg && !strings.EqualFold(name, keepFileName) {
			_ = os.Remove(fullPath)
		}
	}
	return nil
}

func parseVersionFromMSIFileName(name string) (SemVer, error) {
	var rest string
	switch {
	case strings.HasPrefix(name, assetNamePrefix):
		rest = strings.TrimPrefix(name, assetNamePrefix)
	case strings.HasPrefix(name, legacyAssetNamePrefix):
		rest = strings.TrimPrefix(name, legacyAssetNamePrefix)
	default:
		return SemVer{}, ErrInvalidSemVer
	}
	lower := strings.ToLower(rest)
	if !strings.HasSuffix(lower, ".msi") {
		return SemVer{}, ErrInvalidSemVer
	}
	stem := rest[:len(rest)-len(".msi")]
	if !strings.HasSuffix(strings.ToLower(stem), windowsMSIArchToken) {
		return SemVer{}, ErrInvalidSemVer
	}
	verStr := stem[:len(stem)-len(windowsMSIArchToken)]
	return ParseSemVer(verStr)
}

func parseVersionFromArchiveFileName(name string) (SemVer, error) {
	var rest string
	switch {
	case strings.HasPrefix(name, assetNamePrefix):
		rest = strings.TrimPrefix(name, assetNamePrefix)
	case strings.HasPrefix(name, legacyAssetNamePrefix):
		rest = strings.TrimPrefix(name, legacyAssetNamePrefix)
	default:
		return SemVer{}, ErrInvalidSemVer
	}
	lower := strings.ToLower(rest)
	if !strings.HasSuffix(lower, archiveAssetSuffix) {
		return SemVer{}, ErrInvalidSemVer
	}
	stem := rest[:len(rest)-len(archiveAssetSuffix)]
	dash := strings.IndexByte(stem, '-')
	if dash <= 0 {
		return SemVer{}, ErrInvalidSemVer
	}
	return ParseSemVer(stem[:dash])
}

func cleanupOldInstallBackups(exePath string) {
	cleaned := cleanAbsPath(exePath)
	if cleaned == "" {
		return
	}
	dir := filepath.Dir(cleaned)
	var specs []rootCleanup

	if strings.EqualFold(filepath.Base(dir), "MacOS") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), "Contents") {
		appRoot := filepath.Dir(filepath.Dir(dir))
		parent := filepath.Dir(appRoot)
		if parent != appRoot {
			base := filepath.Base(appRoot)
			specs = append(specs, rootCleanup{
				root:               appRoot,
				legacyOldToken:     "AS Auto Switcher.app.old_",
				newPrefix:          "." + base + ".new_",
				legacyNewPrefix:    ".AS Auto Switcher.app.new_",
				canonicalNewPrefix: ".switchacc.app.new_",
			})
		}
	} else if strings.EqualFold(filepath.Base(dir), "bin") {
		installRoot := filepath.Dir(dir)
		parent := filepath.Dir(installRoot)
		if parent != installRoot {
			base := filepath.Base(installRoot)
			specs = append(specs, rootCleanup{
				root:               installRoot,
				legacyOldToken:     "as-auto-switcher.old_",
				newPrefix:          "." + base + ".new_",
				legacyNewPrefix:    ".as-auto-switcher.new_",
				canonicalNewPrefix: ".switchacc.new_",
			})
		}
	}

	for _, sp := range specs {
		parent := filepath.Dir(sp.root)
		oldPrefix := filepath.Base(sp.root) + ".old_"
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, oldPrefix) ||
				(sp.legacyOldToken != "" && strings.HasPrefix(name, sp.legacyOldToken)) ||
				(sp.newPrefix != "" && strings.HasPrefix(name, sp.newPrefix)) ||
				(sp.legacyNewPrefix != "" && strings.HasPrefix(name, sp.legacyNewPrefix)) ||
				(sp.canonicalNewPrefix != "" && strings.HasPrefix(name, sp.canonicalNewPrefix)) {
				_ = os.RemoveAll(filepath.Join(parent, name))
			}
		}
	}
}

func resolveCanonicalInstallRootForExe(exePath string) string {
	cleaned := cleanAbsPath(exePath)
	if cleaned == "" {
		return ""
	}
	base := filepath.Base(cleaned)
	dir := filepath.Dir(cleaned)
	if strings.EqualFold(base, "switchacc.exe") {
		if strings.EqualFold(filepath.Base(dir), "bin") {
			root := filepath.Dir(dir)
			parent := filepath.Dir(root)
			if parent != root && !strings.EqualFold(filepath.Base(root), "AS_Auto_Switcher") {
				return root
			}
		}
		return ""
	}
	if strings.EqualFold(filepath.Base(dir), "MacOS") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), "Contents") {
		appRoot := filepath.Dir(filepath.Dir(dir))
		parent := filepath.Dir(appRoot)
		if parent != appRoot && strings.EqualFold(filepath.Base(appRoot), "switchacc.app") {
			return appRoot
		}
		return ""
	}
	if strings.EqualFold(filepath.Base(dir), "bin") {
		root := filepath.Dir(dir)
		parent := filepath.Dir(root)
		if parent != root && !strings.EqualFold(filepath.Base(root), "as-auto-switcher") {
			return root
		}
	}
	return ""
}

func parseBackupMetaMigratedVersion(metaPath string) (SemVer, error) {
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return SemVer{}, err
	}
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "migrated_version=") {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "migrated_version="))
			return ParseSemVer(val)
		}
	}
	return SemVer{}, fmt.Errorf("%w: migrated_version not found in %s", ErrInvalidSemVer, metaPath)
}

func cleanupRetiredLegacyDataBackupAt(backupDir, activeStoreDir, currentVersion string) error {
	cleanedBackup := cleanAbsPath(backupDir)
	if cleanedBackup == "" || filepath.Dir(cleanedBackup) == cleanedBackup {
		return nil
	}
	info, err := os.Stat(cleanedBackup)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	curVer, err := ParseSemVer(currentVersion)
	if err != nil {
		return nil
	}
	migratedVer, err := parseBackupMetaMigratedVersion(filepath.Join(cleanedBackup, ".backup_meta"))
	if err != nil {
		return nil
	}
	if compareSemVer(curVer, migratedVer) <= 0 {
		return nil
	}
	cleanedStore := cleanAbsPath(activeStoreDir)
	if cleanedStore == "" || strings.EqualFold(filepath.Clean(cleanedStore), filepath.Clean(cleanedBackup)) {
		return nil
	}
	storeInfo, err := os.Stat(cleanedStore)
	if err != nil || !storeInfo.IsDir() {
		return nil
	}
	return os.RemoveAll(cleanedBackup)
}

func cleanupRetiredLegacyDataBackup(exePath, currentVersion string) {
	if IsDevRepoExecutable(exePath, DefaultMaxParentWalk) {
		return
	}
	installRoot := resolveCanonicalInstallRootForExe(exePath)
	if installRoot == "" {
		return
	}
	backupDir := paths.LegacyDataBackupDir(installRoot)
	if backupDir == "" {
		return
	}
	activeStoreDir := storage.ResolveRootStoreDir("", exePath)
	curVer, err := ParseSemVer(currentVersion)
	if err != nil {
		return
	}
	_ = cleanupRetiredLegacyDataBackupAt(backupDir, activeStoreDir, fmt.Sprintf("%d.%d.%d", curVer.Major, curVer.Minor, curVer.Patch))
}

func CleanupStartupArtifacts(exePath, localAppDataDir, currentVersion string) error {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = version.Version
	}
	curVer, curVerErr := ParseSemVer(currentVersion)
	hasCurVer := curVerErr == nil

	var firstErr error
	recordErr := func(err error) {
		if err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}

	cleanedExe := cleanAbsPath(exePath)
	if cleanedExe != "" {
		exeDir := filepath.Dir(cleanedExe)
		legacySidecars := []string{
			".switchacc.exe.old",
			".switchacc.exe.download",
			".switchacc.exe.new",
			".AS_Auto_Switcher.exe.old",
			".AS_Auto_Switcher.exe.download",
			".AS_Auto_Switcher.exe.new",
		}
		for _, name := range legacySidecars {
			recordErr(os.Remove(filepath.Join(exeDir, name)))
		}
		cleanupOldInstallBackups(cleanedExe)
		cleanupRetiredLegacyDataBackup(cleanedExe, currentVersion)
	}

	stagingDir := resolveStagingDirForFolder(localAppDataDir, stagingFolderName)
	legacyStagingDir := resolveStagingDirForFolder(localAppDataDir, legacyStagingFolderName)
	if legacyStagingDir != "" && !strings.EqualFold(filepath.Clean(legacyStagingDir), filepath.Clean(stagingDir)) {
		if _, err := os.Stat(legacyStagingDir); err == nil {
			recordErr(os.RemoveAll(legacyStagingDir))
		}
	}

	entries, err := os.ReadDir(stagingDir)
	if err != nil {
		if !os.IsNotExist(err) {
			recordErr(err)
		}
		return firstErr
	}

	for _, entry := range entries {
		name := entry.Name()
		lower := strings.ToLower(name)
		fullPath := filepath.Join(stagingDir, name)
		if entry.IsDir() {
			if strings.HasPrefix(lower, "prepare_extract_") {
				recordErr(os.RemoveAll(fullPath))
			}
			continue
		}
		if strings.HasSuffix(lower, ".download") {
			recordErr(os.Remove(fullPath))
			continue
		}
		if strings.HasPrefix(lower, "msi_update_helper_") && strings.HasSuffix(lower, ".ps1") {
			if info, statErr := entry.Info(); statErr == nil && time.Since(info.ModTime()) > staleHelperAgeCutoff {
				recordErr(os.Remove(fullPath))
			}
			continue
		}
		if (strings.HasPrefix(name, assetNamePrefix) || strings.HasPrefix(name, legacyAssetNamePrefix)) && strings.HasSuffix(lower, archiveAssetSuffix) {
			if hasCurVer {
				if pkgVer, verErr := parseVersionFromArchiveFileName(name); verErr == nil && compareSemVer(pkgVer, curVer) <= 0 {
					recordErr(os.Remove(fullPath))
				}
			}
			continue
		}
		if (strings.HasPrefix(name, assetNamePrefix) || strings.HasPrefix(name, legacyAssetNamePrefix)) && strings.HasSuffix(lower, ".msi") {
			if hasCurVer {
				if pkgVer, verErr := parseVersionFromMSIFileName(name); verErr == nil && compareSemVer(pkgVer, curVer) <= 0 {
					recordErr(os.Remove(fullPath))
				}
			}
			continue
		}
	}
	return firstErr
}

func StageAndVerifyAsset(ctx context.Context, client *Client, req StageRequest) (StageResult, error) {
	if client == nil {
		client = NewClientWithConfig(nil, version.Version, 0, 0, 0)
	}
	var (
		stPaths StagingPaths
		err     error
	)
	if strings.TrimSpace(req.TargetOS) != "" || strings.TrimSpace(req.TargetArch) != "" {
		stPaths, err = ResolveStagingPathsForTarget(req.Mode, req.TargetVersion, req.ExecutablePath, req.LocalAppDataDir, req.TargetOS, req.TargetArch)
	} else {
		stPaths, err = ResolveStagingPaths(req.Mode, req.TargetVersion, req.ExecutablePath, req.LocalAppDataDir)
	}
	if err != nil {
		return StageResult{}, err
	}

	if info, statErr := os.Stat(stPaths.StagedPath); statErr == nil && !info.IsDir() && info.Size() > 0 {
		if req.OnVerifying != nil {
			req.OnVerifying()
		}
		if verifyErr := verifyStagedCandidate(req.Mode, stPaths.StagedPath, req.ExpectedSHA256, req.MinSize); verifyErr == nil {
			_ = os.Remove(stPaths.DownloadPath)
			_ = CleanupStaleMSIStaging(stPaths.StagingDir, filepath.Base(stPaths.StagedPath))
			return StageResult{
				Paths:       stPaths,
				ReusedCache: true,
			}, nil
		}
		_ = os.Remove(stPaths.StagedPath)
	}

	_ = os.Remove(stPaths.DownloadPath)
	if _, err := client.DownloadToFile(ctx, req.Asset.BrowserDownloadURL, stPaths.DownloadPath, req.Asset.Size); err != nil {
		return StageResult{}, err
	}
	if req.OnVerifying != nil {
		req.OnVerifying()
	}
	if err := verifyStagedCandidate(req.Mode, stPaths.DownloadPath, req.ExpectedSHA256, req.MinSize); err != nil {
		_ = os.Remove(stPaths.DownloadPath)
		return StageResult{}, err
	}
	if err := os.Rename(stPaths.DownloadPath, stPaths.StagedPath); err != nil {
		_ = os.Remove(stPaths.DownloadPath)
		return StageResult{}, fmt.Errorf("promote staged asset: %w", err)
	}
	_ = CleanupStaleMSIStaging(stPaths.StagingDir, filepath.Base(stPaths.StagedPath))
	return StageResult{
		Paths:       stPaths,
		ReusedCache: false,
	}, nil
}
