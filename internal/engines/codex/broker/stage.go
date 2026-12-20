package broker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"switchacc/internal/platform/credentialio"
	"switchacc/internal/platform/paths"
)

type StagedBroker struct {
	Path           string
	SHA16          string
	IsSelfFallback bool
}

type stagedBrokerMeta struct {
	SHA256            string `json:"sha256"`
	SourceSize        int64  `json:"source_size"`
	SourceModTimeUnix int64  `json:"source_mod_time_unix"`
	IsSelfFallback    bool   `json:"is_self_fallback"`
}

var stageBrokerMu sync.Mutex

// StageBrokerBinary stages codex-broker.exe into the per-user broker cache directory.
func StageBrokerBinary(ctx context.Context, installRoot string) (StagedBroker, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return StagedBroker{}, err
	}
	selfExe, _ := os.Executable()
	selfExe = paths.CleanAbs(selfExe)

	srcPath, isSelfFallback, err := resolveBrokerSourceBinary(installRoot, selfExe)
	if err != nil {
		return StagedBroker{}, err
	}

	cacheDir := strings.TrimSpace(paths.CodexBrokerCacheDir())
	if cacheDir == "" {
		return StagedBroker{}, errors.New("codex broker cache directory unavailable")
	}

	return stageBrokerBinaryToDir(ctx, srcPath, cacheDir, isSelfFallback)
}

func resolveBrokerSourceBinary(installRoot, selfExe string) (string, bool, error) {
	var candidates []string
	if trimmed := strings.TrimSpace(selfExe); trimmed != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(trimmed), "codex-broker.exe"))
	}
	if trimmed := strings.TrimSpace(installRoot); trimmed != "" {
		if p := paths.CodexBrokerBinaryPath(trimmed); p != "" {
			candidates = append(candidates, p)
		}
	}
	if defaultRoot := paths.InstallRootDir(); defaultRoot != "" {
		if p := paths.CodexBrokerBinaryPath(defaultRoot); p != "" {
			candidates = append(candidates, p)
		}
	}

	seen := make(map[string]struct{}, len(candidates))
	for _, cand := range candidates {
		abs := paths.CleanAbs(cand)
		if abs == "" {
			continue
		}
		key := strings.ToLower(abs)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		info, err := os.Stat(abs)
		if err == nil && !info.IsDir() && info.Size() > 0 {
			return abs, false, nil
		}
	}

	if trimmed := strings.TrimSpace(selfExe); trimmed != "" {
		info, err := os.Stat(trimmed)
		if err == nil && !info.IsDir() && info.Size() > 0 {
			return paths.CleanAbs(trimmed), true, nil
		}
	}

	return "", false, errors.New("unable to locate codex-broker companion binary or self executable")
}

func stageBrokerBinaryToDir(ctx context.Context, srcPath, cacheDir string, isSelfFallback bool) (StagedBroker, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return StagedBroker{}, err
	}
	srcPath = paths.CleanAbs(srcPath)
	cacheDir = paths.CleanAbs(cacheDir)
	if srcPath == "" || cacheDir == "" {
		return StagedBroker{}, errors.New("empty broker source or cache directory")
	}

	stageBrokerMu.Lock()
	defer stageBrokerMu.Unlock()

	srcInfo, err := os.Stat(srcPath)
	if err != nil || srcInfo.IsDir() {
		if err == nil {
			err = errors.New("source is a directory")
		}
		return StagedBroker{}, fmt.Errorf("codex-broker source unavailable: %w", err)
	}

	fullHash, err := hashFileSHA256(ctx, srcPath)
	if err != nil {
		return StagedBroker{}, fmt.Errorf("hash codex-broker source: %w", err)
	}
	sha16 := fullHash
	if len(sha16) > 16 {
		sha16 = sha16[:16]
	}

	if err := credentialio.PrivateDir(cacheDir); err != nil {
		return StagedBroker{}, fmt.Errorf("prepare broker cache dir: %w", err)
	}

	versionDir := filepath.Join(cacheDir, sha16)
	if err := credentialio.PrivateDir(versionDir); err != nil {
		return StagedBroker{}, fmt.Errorf("prepare broker version dir: %w", err)
	}

	dstPath := filepath.Join(versionDir, "codex-broker.exe")
	metaPath := filepath.Join(versionDir, "stage_meta.json")

	if dstInfo, err := os.Stat(dstPath); err == nil && !dstInfo.IsDir() && dstInfo.Size() == srcInfo.Size() {
		if rawMeta, err := credentialio.Read(metaPath); err == nil {
			var meta stagedBrokerMeta
			if json.Unmarshal(rawMeta, &meta) == nil &&
				meta.SHA256 == fullHash &&
				meta.SourceSize == srcInfo.Size() &&
				meta.IsSelfFallback == isSelfFallback {
				pruneObsoleteBrokerDirs(cacheDir, sha16)
				return StagedBroker{
					Path:           paths.CleanAbs(dstPath),
					SHA16:          sha16,
					IsSelfFallback: isSelfFallback,
				}, nil
			}
		}
	}

	if err := credentialio.AtomicCopyFile(ctx, srcPath, dstPath); err != nil {
		return StagedBroker{}, fmt.Errorf("stage codex-broker binary: %w", err)
	}

	meta := stagedBrokerMeta{
		SHA256:            fullHash,
		SourceSize:        srcInfo.Size(),
		SourceModTimeUnix: srcInfo.ModTime().Unix(),
		IsSelfFallback:    isSelfFallback,
	}
	rawMeta, err := json.Marshal(meta)
	if err != nil {
		return StagedBroker{}, fmt.Errorf("write broker stage metadata: %w", err)
	}
	if err := credentialio.Write(metaPath, rawMeta); err != nil {
		return StagedBroker{}, fmt.Errorf("write broker stage metadata: %w", err)
	}

	pruneObsoleteBrokerDirs(cacheDir, sha16)
	return StagedBroker{
		Path:           paths.CleanAbs(dstPath),
		SHA16:          sha16,
		IsSelfFallback: isSelfFallback,
	}, nil
}

func hashFileSHA256(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return "", readErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func pruneObsoleteBrokerDirs(cacheDir, keepDir string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.EqualFold(name, keepDir) || strings.EqualFold(name, "sessions") {
			continue
		}
		target := filepath.Join(cacheDir, name)
		if err := credentialio.CheckPath(target); err != nil {
			continue
		}
		_ = os.RemoveAll(target)
	}
}
