// Reconstructed from switchacc.exe (.text 0x140b852e0..0x140b8dae0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type countingReader struct {
	r            io.Reader
	total        int64
	readBytes    int64
	lastReported float64
	onFraction   func(float64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 && c.total > 0 && c.onFraction != nil {
		c.readBytes += int64(n)
		frac := float64(c.readBytes) / float64(c.total)
		if frac > 1.0 {
			frac = 1.0
		}
		if frac-c.lastReported >= 0.01 || frac >= 1.0 {
			c.lastReported = frac
			c.onFraction(frac)
		}
	}
	return n, err
}

type extractFS struct {
	lstat        func(string) (fs.FileInfo, error)
	readlink     func(string) (string, error)
	symlink      func(string, string) error
	evalSymlinks func(string) (string, error)
	walkDir      func(string, fs.WalkDirFunc) error
}

func defaultExtractFS() extractFS {
	return extractFS{
		lstat:        os.Lstat,
		readlink:     os.Readlink,
		symlink:      os.Symlink,
		evalSymlinks: filepath.EvalSymlinks,
		walkDir:      filepath.WalkDir,
	}
}

func (p *PreparedArchive) Cleanup() {
	if p == nil {
		return
	}
	stage := cleanAbsPath(p.SameFSStage)
	p.SameFSStage = ""
	if stage == "" || isFilesystemRoot(stage) {
		return
	}
	_ = os.RemoveAll(stage)
}

func archiveRelativeExecutables(mode InstallMode) (mainRel, ceoKitRel, codexBrokerRel string) {
	if mode == InstallModeMacArchive {
		return filepath.Join("Contents", "MacOS", "switchacc"),
			filepath.Join("Contents", "MacOS", "ceo-kit"),
			filepath.Join("Contents", "MacOS", "codex-broker")
	}
	return filepath.Join("bin", "switchacc"),
		filepath.Join("bin", "ceo-kit"),
		filepath.Join("bin", "codex-broker")
}

func resolveArchiveRelaunchExe(mode InstallMode, targetRoot, override string) string {
	if cleaned := cleanAbsPath(override); cleaned != "" {
		return cleaned
	}
	if mode == InstallModeMacArchive {
		return filepath.Join(targetRoot, "Contents", "MacOS", "switchacc")
	}
	return filepath.Join(targetRoot, "bin", "switchacc")
}

func isFilesystemRoot(p string) bool {
	cleaned := cleanAbsPath(p)
	if cleaned == "" {
		return false
	}
	return filepath.Dir(cleaned) == cleaned
}

func isPathWithinRoot(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func verifyNoSymlinkAncestorsWithFS(efs extractFS, root, relSlashPath string) error {
	info, err := efs.lstat(root)
	if err != nil {
		return fmt.Errorf("%w: inspect root %s: %v", ErrInvalidBinaryHeader, root, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: extraction root %s is not a real directory", ErrInvalidBinaryHeader, root)
	}
	for _, anc := range tarPathAncestors(relSlashPath) {
		ancFull := filepath.Join(root, filepath.FromSlash(anc))
		ancInfo, err := efs.lstat(ancFull)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("%w: inspect ancestor %s: %v", ErrInvalidBinaryHeader, ancFull, err)
		}
		if ancInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink ancestor %q rejected for %q", ErrInvalidBinaryHeader, anc, relSlashPath)
		}
		if !ancInfo.IsDir() {
			return fmt.Errorf("%w: non-directory ancestor %q rejected for %q", ErrInvalidBinaryHeader, anc, relSlashPath)
		}
	}
	return nil
}

func validateExtractedExecutable(root, relExe string) error {
	efs := defaultExtractFS()
	relSlash := filepath.ToSlash(relExe)
	if err := verifyNoSymlinkAncestorsWithFS(efs, root, relSlash); err != nil {
		return err
	}
	full := filepath.Join(root, relExe)
	info, err := efs.lstat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return fmt.Errorf("%w: executable missing, non-regular, or empty at %s", ErrInvalidBinaryHeader, full)
	}
	return nil
}

func validateOptionalExtractedExecutable(root, relExe string) (bool, error) {
	efs := defaultExtractFS()
	relSlash := filepath.ToSlash(relExe)
	if err := verifyNoSymlinkAncestorsWithFS(efs, root, relSlash); err != nil {
		return false, err
	}
	full := filepath.Join(root, relExe)
	info, err := efs.lstat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("%w: inspect optional executable %s: %v", ErrInvalidBinaryHeader, full, err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return false, fmt.Errorf("%w: optional executable non-regular or empty at %s", ErrInvalidBinaryHeader, full)
	}
	return true, nil
}

func verifyExtractedSymlinksWithFS(efs extractFS, root string) error {
	return efs.walkDir(root, func(curPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("%w: walk extracted tree %s: %v", ErrInvalidBinaryHeader, curPath, walkErr)
		}
		if curPath == root {
			return nil
		}
		info, err := efs.lstat(curPath)
		if err != nil {
			return fmt.Errorf("%w: lstat extracted entry %s: %v", ErrInvalidBinaryHeader, curPath, err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		rel, err := filepath.Rel(root, curPath)
		if err != nil || !isPathWithinRoot(root, curPath) {
			return fmt.Errorf("%w: extracted symlink outside root: %s", ErrInvalidBinaryHeader, curPath)
		}

		queue := strings.Split(filepath.ToSlash(rel), "/")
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
					return fmt.Errorf("%w: extracted symlink %q escapes extraction root", ErrInvalidBinaryHeader, curPath)
				}
				resolved = resolved[:len(resolved)-1]
				continue
			}
			candRel := seg
			if len(resolved) > 0 {
				candRel = strings.Join(resolved, "/") + "/" + seg
			}
			candFull := filepath.Join(root, filepath.FromSlash(candRel))
			candInfo, statErr := efs.lstat(candFull)
			if statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					resolved = append(resolved, seg)
					continue
				}
				return fmt.Errorf("%w: inspect symlink resolution step %s: %v", ErrInvalidBinaryHeader, candFull, statErr)
			}
			if candInfo.Mode()&os.ModeSymlink != 0 {
				steps++
				if steps > maxTarSymlinkDepth {
					return fmt.Errorf("%w: symlink loop or excessive chain at %q", ErrInvalidBinaryHeader, curPath)
				}
				rawTarget, readErr := efs.readlink(candFull)
				if readErr != nil {
					return fmt.Errorf("%w: readlink %s: %v", ErrInvalidBinaryHeader, candFull, readErr)
				}
				trimmed := strings.TrimSpace(rawTarget)
				if trimmed == "" || strings.IndexRune(trimmed, 0) >= 0 || filepath.IsAbs(trimmed) {
					return fmt.Errorf("%w: unsafe symlink target %q at %q", ErrInvalidBinaryHeader, rawTarget, candFull)
				}
				if hasWindowsDrivePrefix(trimmed) {
					return fmt.Errorf("%w: drive-qualified symlink target %q at %q", ErrInvalidBinaryHeader, rawTarget, candFull)
				}
				normTarget := strings.ReplaceAll(trimmed, `\`, "/")
				if strings.HasPrefix(normTarget, "/") {
					return fmt.Errorf("%w: unsafe symlink target %q at %q", ErrInvalidBinaryHeader, rawTarget, candFull)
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

		finalPath := root
		if len(resolved) > 0 {
			finalPath = filepath.Join(root, filepath.FromSlash(strings.Join(resolved, "/")))
		}
		if !isPathWithinRoot(root, finalPath) {
			return fmt.Errorf("%w: resolved symlink %q escapes extraction root", ErrInvalidBinaryHeader, curPath)
		}
		if evalPath, evalErr := efs.evalSymlinks(curPath); evalErr == nil {
			if !isPathWithinRoot(root, evalPath) {
				return fmt.Errorf("%w: EvalSymlinks verification failed for %q -> %q: %v", ErrInvalidBinaryHeader, curPath, evalPath, nil)
			}
		}
		return nil
	})
}

func extractTarGzSafeWithProgress(ctx context.Context, archivePath, destRoot string, onFraction func(float64)) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive %s: %w", archivePath, err)
	}
	defer f.Close()

	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return fmt.Errorf("create extract dir %s: %w", destRoot, err)
	}
	cleanRoot := cleanAbsPath(destRoot)
	efs := defaultExtractFS()
	rootInfo, err := efs.lstat(cleanRoot)
	if err != nil || rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return fmt.Errorf("%w: extraction root %s is not a real directory", ErrInvalidBinaryHeader, cleanRoot)
	}

	var src io.Reader = f
	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 && onFraction != nil {
		src = &countingReader{
			r:          f,
			total:      info.Size(),
			onFraction: onFraction,
		}
	}

	gz, err := gzip.NewReader(src)
	if err != nil {
		return fmt.Errorf("%w: open gzip: %v", ErrInvalidBinaryHeader, err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: read tar entry: %v", ErrInvalidBinaryHeader, err)
		}
		cleanRel, err := sanitizeTarEntryPath(hdr.Name)
		if err != nil {
			return err
		}
		if cleanRel == "." {
			if hdr.Typeflag != tar.TypeDir {
				return fmt.Errorf("%w: non-directory root entry %q rejected", ErrInvalidBinaryHeader, hdr.Name)
			}
			continue
		}
		targetPath := filepath.Join(cleanRoot, filepath.FromSlash(cleanRel))
		if !isPathWithinRoot(cleanRoot, targetPath) {
			return fmt.Errorf("%w: archive entry escapes extraction root: %q", ErrInvalidBinaryHeader, hdr.Name)
		}
		if err := verifyNoSymlinkAncestorsWithFS(efs, cleanRoot, cleanRel); err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if info, statErr := efs.lstat(targetPath); statErr == nil {
				if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
					return fmt.Errorf("%w: directory entry %q conflicts with existing symlink or non-directory", ErrInvalidBinaryHeader, cleanRel)
				}
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("%w: inspect dir target %s: %v", ErrInvalidBinaryHeader, targetPath, statErr)
			} else if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return fmt.Errorf("extract dir %s: %w", targetPath, err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > maxTarEntryBytes {
				return fmt.Errorf("%w: tar entry %q exceeds size limit (%d bytes)", ErrInvalidBinaryHeader, cleanRel, hdr.Size)
			}
			if info, statErr := efs.lstat(targetPath); statErr == nil {
				if info.Mode().IsRegular() {
					return fmt.Errorf("%w: duplicate regular file entry %q rejected", ErrInvalidBinaryHeader, cleanRel)
				}
				return fmt.Errorf("%w: regular file entry %q conflicts with existing symlink or non-regular entry", ErrInvalidBinaryHeader, cleanRel)
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("%w: inspect file target %s: %v", ErrInvalidBinaryHeader, targetPath, statErr)
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return fmt.Errorf("mkdir parent for %s: %w", targetPath, err)
			}
			mode := fs.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
			if err != nil {
				return fmt.Errorf("create extracted file %s: %w", targetPath, err)
			}
			limited := io.LimitReader(tr, maxTarEntryBytes+1)
			written, copyErr := io.Copy(outFile, limited)
			closeErr := outFile.Close()
			if copyErr != nil {
				return fmt.Errorf("write extracted file %s: %w", targetPath, copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close extracted file %s: %w", targetPath, closeErr)
			}
			if written > maxTarEntryBytes {
				return fmt.Errorf("%w: tar entry %q exceeded max extracted bytes", ErrInvalidBinaryHeader, cleanRel)
			}
			_ = os.Chmod(targetPath, mode)
		case tar.TypeSymlink:
			if !isSafeTarLinkTarget(cleanRel, hdr.Linkname) {
				return fmt.Errorf("%w: unsafe symlink %q -> %q", ErrInvalidBinaryHeader, cleanRel, hdr.Linkname)
			}
			if _, statErr := efs.lstat(targetPath); statErr == nil {
				return fmt.Errorf("%w: symlink entry %q cannot overwrite existing path", ErrInvalidBinaryHeader, cleanRel)
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("%w: inspect symlink target %s: %v", ErrInvalidBinaryHeader, targetPath, statErr)
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return fmt.Errorf("mkdir parent for symlink %s: %w", targetPath, err)
			}
			if err := efs.symlink(hdr.Linkname, targetPath); err != nil {
				return fmt.Errorf("create symlink %s: %w", targetPath, err)
			}
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		default:
			return fmt.Errorf("%w: unsupported tar entry type %d for %q", ErrInvalidBinaryHeader, hdr.Typeflag, hdr.Name)
		}
	}

	return verifyExtractedSymlinksWithFS(efs, cleanRoot)
}

func copyTree(srcRoot, dstRoot string) error {
	return filepath.WalkDir(srcRoot, func(curPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcRoot, curPath)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dstRoot, rel)
		info, err := os.Lstat(curPath)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(curPath)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return err
			}
			_ = os.Remove(dstPath)
			return os.Symlink(target, dstPath)
		}
		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode().Perm())
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		in, err := os.Open(curPath)
		if err != nil {
			return err
		}
		defer in.Close()

		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		return os.Chmod(dstPath, info.Mode().Perm())
	})
}

func copyTreeNonOverwriting(srcRoot, dstRoot string) error {
	return filepath.WalkDir(srcRoot, func(curPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcRoot, curPath)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dstRoot, rel)
		info, err := os.Lstat(curPath)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if _, statErr := os.Lstat(dstPath); statErr == nil {
				return nil
			}
			target, err := os.Readlink(curPath)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return err
			}
			return os.Symlink(target, dstPath)
		}
		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode().Perm())
		}
		if _, statErr := os.Lstat(dstPath); statErr == nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		in, err := os.Open(curPath)
		if err != nil {
			return err
		}
		defer in.Close()

		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, info.Mode().Perm())
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return nil
			}
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			_ = os.Remove(dstPath)
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		return os.Chmod(dstPath, info.Mode().Perm())
	})
}

func moveTreeAcrossFilesystems(srcRoot, dstRoot string) error {
	if err := os.Rename(srcRoot, dstRoot); err == nil {
		return nil
	}
	if err := copyTree(srcRoot, dstRoot); err != nil {
		_ = os.RemoveAll(dstRoot)
		return err
	}
	_ = os.RemoveAll(srcRoot)
	return nil
}

func preserveUserDataIntoNewRoot(mode InstallMode, oldRoot, newRoot, targetVersion string) error {
	var relDirs []string
	if mode == InstallModeMacArchive {
		relDirs = []string{
			filepath.Join("Contents", "MacOS", "accounts_store"),
			filepath.Join("Contents", "MacOS", "logs"),
			filepath.Join("Contents", "accounts_store"),
			filepath.Join("Contents", "logs"),
		}
	} else {
		relDirs = []string{
			"accounts_store",
			"logs",
		}
	}
	for _, rel := range relDirs {
		srcDir := filepath.Join(oldRoot, rel)
		info, err := os.Stat(srcDir)
		if err != nil || !info.IsDir() {
			continue
		}
		dstDir := filepath.Join(newRoot, rel)
		if err := copyTreeNonOverwriting(srcDir, dstDir); err != nil {
			return fmt.Errorf("preserve user data %s: %w", rel, err)
		}
	}

	if mode == InstallModeLinuxArchive {
		dstManifest := filepath.Join(newRoot, ".install_manifest")
		if _, err := os.Lstat(dstManifest); errors.Is(err, os.ErrNotExist) {
			oldManifest := filepath.Join(oldRoot, ".install_manifest")
			if raw, readErr := os.ReadFile(oldManifest); readErr == nil && len(raw) > 0 {
				if err := os.WriteFile(dstManifest, raw, 0o644); err != nil {
					return fmt.Errorf("preserve %s: %w", ".install_manifest", err)
				}
			} else {
				ver := strings.TrimSpace(targetVersion)
				if ver == "" {
					ver = "updated"
				}
				nowStr := time.Now().UTC().Format(time.RFC3339)
				content := fmt.Sprintf("version=%s\nupdated_at=%s\nmigrated_at=%s\nsource=%s\n", ver, nowStr, nowStr, oldRoot)
				if err := os.WriteFile(dstManifest, []byte(content), 0o644); err != nil {
					return fmt.Errorf("write %s: %w", ".install_manifest", err)
				}
			}
		}
	}
	return nil
}

func syncPOSIXCeoKitSymlinkAfterArchiveUpdate(mode InstallMode, targetRoot string) {
	// No-op on Windows builds.
}

func PrepareStagedArchive(ctx context.Context, req ApplyArchiveRequest) (*PreparedArchive, error) {
	if !req.Mode.IsArchiveMode() {
		return nil, fmt.Errorf("%w: archive apply only supports mac_archive and linux_archive (got %q)", ErrUnsupportedPlatform, req.Mode)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	stagedArchive := cleanAbsPath(req.StagedArchive)
	if stagedArchive == "" {
		return nil, fmt.Errorf("%w: staged archive path is empty", ErrNotReady)
	}
	info, err := os.Stat(stagedArchive)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil, fmt.Errorf("%w: staged archive unavailable at %s", ErrNotReady, stagedArchive)
	}

	installRoot := cleanAbsPath(req.InstallRoot)
	if installRoot == "" || isFilesystemRoot(installRoot) {
		return nil, fmt.Errorf("%w: invalid install root %q", ErrInstallRootMissing, req.InstallRoot)
	}
	exePath := strings.TrimSpace(req.ExecutablePath)
	if exePath == "" {
		if resolved, exeErr := os.Executable(); exeErr == nil {
			exePath = resolved
		}
	}
	if isPathTranslocated(installRoot) || isPathTranslocated(exePath) {
		return nil, fmt.Errorf("%w: macOS App Translocation path detected", ErrManualUpdateRequired)
	}
	if rootInfo, statErr := os.Stat(installRoot); statErr != nil || !rootInfo.IsDir() {
		return nil, fmt.Errorf("%w: install root %s is unavailable", ErrInstallRootMissing, installRoot)
	}

	targetRoot := resolveCanonicalPOSIXTargetRoot(req.Mode, installRoot)
	migratingLegacyRoot := targetRoot != "" && targetRoot != installRoot
	writableCheck := req.writableCheck
	if writableCheck == nil {
		writableCheck = isDirWritable
	}
	installParent := filepath.Dir(installRoot)
	if !writableCheck(installParent) {
		return nil, fmt.Errorf("%w: install location %s is read-only", ErrManualUpdateRequired, installParent)
	}
	targetPreExists := false
	if migratingLegacyRoot {
		targetParent := filepath.Dir(targetRoot)
		if !writableCheck(targetParent) {
			return nil, fmt.Errorf("%w: canonical target location %s is read-only", ErrManualUpdateRequired, targetParent)
		}
		if tInfo, tErr := os.Stat(targetRoot); tErr == nil {
			if !tInfo.IsDir() {
				return nil, fmt.Errorf("%w: canonical target path %s is not a directory", ErrManualUpdateRequired, targetRoot)
			}
			targetPreExists = true
		}
	}

	emitProgress := func(stage ArchiveStage, fraction float64) {
		if req.OnProgress != nil {
			req.OnProgress(ArchiveProgress{Stage: stage, Fraction: fraction})
		}
	}

	emitProgress(ArchiveStageVerifying, 0.05)
	if err := VerifyBinaryHeader(req.Mode, stagedArchive, DefaultMinArchiveSize); err != nil {
		return nil, err
	}

	stagingDir := cleanAbsPath(req.StagingDir)
	if stagingDir == "" {
		stagingDir = filepath.Dir(stagedArchive)
	}
	ver := strings.TrimSpace(req.TargetVersion)
	if ver == "" {
		ver = "latest"
	}
	stamp := time.Now().UnixNano()
	extractDir := filepath.Join(stagingDir, fmt.Sprintf("prepare_extract_%s_%d", ver, stamp))
	defer func() {
		_ = os.RemoveAll(extractDir)
	}()

	emitProgress(ArchiveStageExtracting, 0.10)
	if err := extractTarGzSafeWithProgress(ctx, stagedArchive, extractDir, func(frac float64) {
		p := 0.10 + frac*0.65
		if p > 1.0 {
			p = 1.0
		}
		emitProgress(ArchiveStageExtracting, p)
	}); err != nil {
		return nil, err
	}

	payloadRoot := extractDir
	if req.Mode == InstallModeMacArchive {
		payloadRoot = filepath.Join(extractDir, "switchacc.app")
	}

	mainRel, ceoKitRel, codexBrokerRel := archiveRelativeExecutables(req.Mode)
	if err := validateExtractedExecutable(payloadRoot, mainRel); err != nil {
		return nil, err
	}
	_ = os.Chmod(filepath.Join(payloadRoot, mainRel), 0o755)
	if ok, err := validateOptionalExtractedExecutable(payloadRoot, ceoKitRel); err != nil {
		return nil, err
	} else if ok {
		_ = os.Chmod(filepath.Join(payloadRoot, ceoKitRel), 0o755)
	}
	if ok, err := validateOptionalExtractedExecutable(payloadRoot, codexBrokerRel); err != nil {
		return nil, err
	} else if ok {
		_ = os.Chmod(filepath.Join(payloadRoot, codexBrokerRel), 0o755)
	}

	emitProgress(ArchiveStageStaging, 0.78)
	finalTarget := targetRoot
	if finalTarget == "" {
		finalTarget = installRoot
	}
	sameFSStage := filepath.Join(filepath.Dir(finalTarget), fmt.Sprintf(".%s.new_%d", filepath.Base(finalTarget), stamp))
	_ = os.RemoveAll(sameFSStage)
	if err := moveTreeAcrossFilesystems(payloadRoot, sameFSStage); err != nil {
		return nil, fmt.Errorf("prepare same-filesystem staged payload: %w", err)
	}
	keepStage := false
	defer func() {
		if !keepStage {
			_ = os.RemoveAll(sameFSStage)
		}
	}()

	if err := validateExtractedExecutable(sameFSStage, mainRel); err != nil {
		return nil, err
	}
	_ = os.Chmod(filepath.Join(sameFSStage, mainRel), 0o755)
	if ok, err := validateOptionalExtractedExecutable(sameFSStage, ceoKitRel); err != nil {
		return nil, err
	} else if ok {
		_ = os.Chmod(filepath.Join(sameFSStage, ceoKitRel), 0o755)
	}
	if ok, err := validateOptionalExtractedExecutable(sameFSStage, codexBrokerRel); err != nil {
		return nil, err
	} else if ok {
		_ = os.Chmod(filepath.Join(sameFSStage, codexBrokerRel), 0o755)
	}

	emitProgress(ArchiveStageStaging, 0.95)
	keepStage = true
	return &PreparedArchive{
		Mode:                req.Mode,
		TargetVersion:       req.TargetVersion,
		StagedArchive:       stagedArchive,
		InstallRoot:         installRoot,
		TargetRoot:          finalTarget,
		MigratingLegacyRoot: migratingLegacyRoot,
		TargetPreExists:     targetPreExists,
		SameFSStage:         sameFSStage,
		Stamp:               stamp,
		RelaunchExePath:     req.RelaunchExePath,
		LaunchApp:           req.LaunchApp,
		beforeSwapNew:       req.beforeSwapNew,
	}, nil
}

func CommitPreparedArchive(prepared *PreparedArchive, releaseLock func()) (string, error) {
	if prepared == nil {
		return "", fmt.Errorf("%w: prepared archive is nil", ErrNotReady)
	}
	if !prepared.Mode.IsArchiveMode() {
		return "", fmt.Errorf("%w: archive commit only supports mac_archive and linux_archive (got %q)", ErrUnsupportedPlatform, prepared.Mode)
	}
	stageDir := cleanAbsPath(prepared.SameFSStage)
	if stageDir == "" || isFilesystemRoot(stageDir) {
		return "", fmt.Errorf("%w: prepared stage directory is empty", ErrNotReady)
	}
	if info, err := os.Stat(stageDir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: prepared stage directory unavailable at %s", ErrNotReady, stageDir)
	}
	installRoot := cleanAbsPath(prepared.InstallRoot)
	if installRoot == "" || isFilesystemRoot(installRoot) {
		return "", fmt.Errorf("%w: invalid install root %q", ErrInstallRootMissing, prepared.InstallRoot)
	}
	targetRoot := cleanAbsPath(prepared.TargetRoot)
	if targetRoot == "" || isFilesystemRoot(targetRoot) {
		return "", fmt.Errorf("%w: invalid target root %q", ErrInstallRootMissing, prepared.TargetRoot)
	}
	stamp := prepared.Stamp
	if stamp <= 0 {
		stamp = time.Now().UnixNano()
	}

	keepStage := false
	defer func() {
		if !keepStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	if err := preserveUserDataIntoNewRoot(prepared.Mode, installRoot, stageDir, prepared.TargetVersion); err != nil {
		return "", err
	}
	if prepared.MigratingLegacyRoot && prepared.TargetPreExists {
		if err := preserveUserDataIntoNewRoot(prepared.Mode, targetRoot, stageDir, prepared.TargetVersion); err != nil {
			return "", err
		}
	}
	if prepared.MigratingLegacyRoot && prepared.Mode == InstallModeLinuxArchive {
		markerPath := filepath.Join(stageDir, ".migrated_from_as_auto_switcher")
		markerBody := fmt.Sprintf("migrated_at=%s\nsource=%s\n", time.Now().UTC().Format(time.RFC3339), installRoot)
		if err := os.WriteFile(markerPath, []byte(markerBody), 0o644); err != nil {
			return "", fmt.Errorf("write linux migration marker: %w", err)
		}
	}

	mainRel, ceoKitRel, codexBrokerRel := archiveRelativeExecutables(prepared.Mode)
	if err := validateExtractedExecutable(stageDir, mainRel); err != nil {
		return "", err
	}
	_ = os.Chmod(filepath.Join(stageDir, mainRel), 0o755)
	if ok, err := validateOptionalExtractedExecutable(stageDir, ceoKitRel); err != nil {
		return "", err
	} else if ok {
		_ = os.Chmod(filepath.Join(stageDir, ceoKitRel), 0o755)
	}
	if ok, err := validateOptionalExtractedExecutable(stageDir, codexBrokerRel); err != nil {
		return "", err
	} else if ok {
		_ = os.Chmod(filepath.Join(stageDir, codexBrokerRel), 0o755)
	}

	if prepared.MigratingLegacyRoot {
		var targetBackup string
		if prepared.TargetPreExists {
			targetBackup = fmt.Sprintf("%s.old_%d", targetRoot, stamp)
			if err := os.Rename(targetRoot, targetBackup); err != nil {
				return "", fmt.Errorf("backup existing canonical target %s: %w", targetRoot, err)
			}
		}
		rollbackTarget := func(swapErr error) error {
			if targetBackup != "" {
				if rbErr := os.Rename(targetBackup, targetRoot); rbErr != nil {
					return fmt.Errorf("migration swap failed (%v) and target rollback failed (%v)", swapErr, rbErr)
				}
			}
			return swapErr
		}
		if prepared.beforeSwapNew != nil {
			if err := prepared.beforeSwapNew(stageDir, targetRoot); err != nil {
				return "", rollbackTarget(fmt.Errorf("pre-swap check failed: %w", err))
			}
		}
		if err := os.Rename(stageDir, targetRoot); err != nil {
			return "", rollbackTarget(fmt.Errorf("promote canonical target %s: %w", targetRoot, err))
		}
		keepStage = true

		legacyBackup := fmt.Sprintf("%s.old_%d", installRoot, stamp)
		if err := os.Rename(installRoot, legacyBackup); err != nil {
			_ = os.Rename(targetRoot, stageDir)
			return "", rollbackTarget(fmt.Errorf("archive legacy install root %s: %w", installRoot, err))
		}
		syncPOSIXCeoKitSymlinkAfterArchiveUpdate(prepared.Mode, targetRoot)
	} else {
		backupRoot := fmt.Sprintf("%s.old_%d", installRoot, stamp)
		if err := os.Rename(installRoot, backupRoot); err != nil {
			return "", fmt.Errorf("backup existing install root %s: %w", installRoot, err)
		}
		rollback := func(swapErr error) error {
			if rbErr := os.Rename(backupRoot, installRoot); rbErr != nil {
				return fmt.Errorf("swap failed (%v) and rollback failed (%v)", swapErr, rbErr)
			}
			return swapErr
		}
		if prepared.beforeSwapNew != nil {
			if err := prepared.beforeSwapNew(stageDir, installRoot); err != nil {
				return "", rollback(fmt.Errorf("pre-swap check failed: %w", err))
			}
		}
		if err := os.Rename(stageDir, installRoot); err != nil {
			return "", rollback(fmt.Errorf("promote staged payload into %s: %w", installRoot, err))
		}
		keepStage = true
		syncPOSIXCeoKitSymlinkAfterArchiveUpdate(prepared.Mode, installRoot)
	}

	if staged := cleanAbsPath(prepared.StagedArchive); staged != "" {
		_ = os.Remove(staged)
	}
	relaunchExe := resolveArchiveRelaunchExe(prepared.Mode, targetRoot, prepared.RelaunchExePath)
	if releaseLock != nil {
		releaseLock()
	}
	launch := prepared.LaunchApp
	if launch == nil {
		launch = relaunchUpgradedApp
	}
	if err := launch(prepared.Mode, targetRoot, relaunchExe); err != nil {
		return "", fmt.Errorf("relaunch upgraded app %s: %w", relaunchExe, err)
	}
	return relaunchExe, nil
}

func ApplyStagedArchive(req ApplyArchiveRequest) (string, error) {
	prepared, err := PrepareStagedArchive(context.Background(), req)
	if err != nil {
		return "", err
	}
	return CommitPreparedArchive(prepared, req.ReleaseLock)
}
