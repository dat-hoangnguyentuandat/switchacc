//go:build windows

package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"switchacc/internal/platform/credentialio"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
)

var (
	ErrMSIXStageFailed = errors.New("failed to stage codex binary from MSIX package")
	msixStageMu        sync.Mutex
)

type msixStageMeta struct {
	PackageFullName   string `json:"packageFullName"`
	SourceSize        int64  `json:"sourceSize"`
	SourceModTimeUnix int64  `json:"sourceModTimeUnix"`
}

func isSafePackageSegment(seg string) bool {
	trimmed := strings.TrimSpace(seg)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return false
	}
	if strings.ContainsAny(trimmed, `/\:`) || strings.Contains(trimmed, "..") {
		return false
	}
	return filepath.Base(trimmed) == trimmed
}

func resolveMSIXSourcePackage(packageFullName string) (string, string, error) {
	pkg := paths.CodexMSIXPackage()
	if pkg.CodexExePath != "" && isRegularExecutable(pkg.CodexExePath) {
		name := strings.TrimSpace(packageFullName)
		if name == "" {
			name = strings.TrimSpace(pkg.PackageFullName)
		}
		if name == "" {
			name = filepath.Base(pkg.PackageRootDir)
		}
		if isSafePackageSegment(name) {
			return paths.CleanAbs(pkg.CodexExePath), name, nil
		}
	}

	// Fallback: inspect running ChatGPT.exe / Codex processes for MSIX install dir
	if procs, err := proc.FindProcesses("ChatGPT.exe"); err == nil {
		for _, p := range procs {
			exe := strings.TrimSpace(p.ExePath)
			if exe == "" {
				continue
			}
			lower := strings.ToLower(exe)
			if !strings.Contains(lower, "openai.codex_") {
				continue
			}
			if strings.Contains(lower, "_arm64__") {
				continue
			}
			appDir := filepath.Dir(exe)
			rootDir := filepath.Dir(appDir)
			pkgName := filepath.Base(rootDir)
			if !isSafePackageSegment(pkgName) {
				continue
			}
			candidate := filepath.Join(appDir, "resources", "codex.exe")
			if isRegularExecutable(candidate) {
				return paths.CleanAbs(candidate), pkgName, nil
			}
		}
	}

	return "", "", ErrMSIXStageFailed
}

func StageMSIXCodexBinary(ctx context.Context, packageFullName string) (string, string, error) {
	srcPath, pkgName, err := resolveMSIXSourcePackage(packageFullName)
	if err != nil {
		return "", "", err
	}
	cacheDir := strings.TrimSpace(paths.CodexStagedBinCacheDir())
	stagedPath, err := stageCodexBinaryFromSource(ctx, srcPath, pkgName, cacheDir)
	if err != nil {
		return "", "", err
	}
	return stagedPath, "msix_staged", nil
}

func stageCodexBinaryFromSource(ctx context.Context, srcPath, packageFullName, cacheDir string) (string, error) {
	pkgName := strings.TrimSpace(packageFullName)
	if !isSafePackageSegment(pkgName) {
		return "", fmt.Errorf("%w: invalid package directory name", ErrMSIXStageFailed)
	}
	cacheDir = strings.TrimSpace(cacheDir)
	if cacheDir == "" {
		return "", fmt.Errorf("%w: empty cache directory", ErrMSIXStageFailed)
	}
	cleanCache := paths.CleanAbs(cacheDir)
	cleanSrc := paths.CleanAbs(srcPath)

	msixStageMu.Lock()
	defer msixStageMu.Unlock()

	srcInfo, err := os.Stat(cleanSrc)
	if err != nil || srcInfo.IsDir() {
		return "", fmt.Errorf("%w: source unavailable: %v", ErrMSIXStageFailed, err)
	}
	if err := credentialio.PrivateDir(cleanCache); err != nil {
		return "", fmt.Errorf("%w: prepare cache dir: %v", ErrMSIXStageFailed, err)
	}

	pkgDir := filepath.Join(cleanCache, pkgName)
	if err := credentialio.PrivateDir(pkgDir); err != nil {
		return "", fmt.Errorf("%w: prepare package dir: %v", ErrMSIXStageFailed, err)
	}

	dstBin := filepath.Join(pkgDir, "codex.exe")
	metaPath := filepath.Join(pkgDir, "stage_meta.json")
	wantMeta := msixStageMeta{
		PackageFullName:   pkgName,
		SourceSize:        srcInfo.Size(),
		SourceModTimeUnix: srcInfo.ModTime().Unix(),
	}

	if rawMeta, err := credentialio.Read(metaPath); err == nil {
		var existing msixStageMeta
		if json.Unmarshal(rawMeta, &existing) == nil &&
			existing.PackageFullName == wantMeta.PackageFullName &&
			existing.SourceSize == wantMeta.SourceSize &&
			existing.SourceModTimeUnix == wantMeta.SourceModTimeUnix &&
			isDirectNativeExecutable(dstBin) {
			pruneObsoleteStagedDirs(cleanCache, pkgName)
			return paths.CleanAbs(dstBin), nil
		}
	}

	if err := credentialio.AtomicCopyFile(ctx, cleanSrc, dstBin); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		return "", fmt.Errorf("%w: atomic copy: %v", ErrMSIXStageFailed, err)
	}

	metaBytes, err := json.Marshal(wantMeta)
	if err != nil {
		return "", fmt.Errorf("%w: marshal metadata: %v", ErrMSIXStageFailed, err)
	}
	if err := credentialio.Write(metaPath, metaBytes); err != nil {
		return "", fmt.Errorf("%w: write metadata: %v", ErrMSIXStageFailed, err)
	}

	pruneObsoleteStagedDirs(cleanCache, pkgName)
	return paths.CleanAbs(dstBin), nil
}

func pruneObsoleteStagedDirs(cacheDir, keepDirName string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if strings.EqualFold(entry.Name(), keepDirName) {
			continue
		}
		target := filepath.Join(cacheDir, entry.Name())
		if err := credentialio.CheckPath(target); err != nil {
			continue
		}
		_ = os.RemoveAll(target)
	}
}
