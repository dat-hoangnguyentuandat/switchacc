// Reconstructed from ceo-kit.exe (.text 0x1401b64c0..0x1401b75c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package patcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"switchacc/internal/platform/fileupdate"
)

// Format identifies the serialization format of an MCP client config file.
type Format string

const (
	FormatJSON Format = "json"
	FormatTOML Format = "toml"
)

// Target describes a single MCP client configuration file to patch or unpatch.
type Target struct {
	Name            string
	Path            string
	Format          Format
	RequireExisting bool
}

// TargetResult reports the outcome of patching or unpatching a single Target.
type TargetResult struct {
	Target        Target
	Status        string
	RecoveryFiles []string
	Err           error
}

// Options configures Apply.
type Options struct {
	BinPath string
	Remove  bool
	Targets []Target
}

func updateConfig(ctx context.Context, target Target, binPath string, remove bool) TargetResult {
	res := TargetResult{
		Target: target,
		Status: string(fileupdate.StatusFailed),
	}
	dir := filepath.Dir(target.Path)
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if remove {
				res.Status = string(fileupdate.StatusUnchanged)
				return res
			}
			if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
				res.Err = mkErr
				return res
			}
		} else {
			res.Err = err
			return res
		}
	}

	upd, err := fileupdate.Update(ctx, target.Path, func(existing []byte, existed bool) ([]byte, bool, error) {
		if target.Format == FormatTOML {
			return TransformTOML(existing, existed, binPath, remove)
		}
		return TransformJSON(existing, existed, binPath, remove)
	})
	res.Status = string(upd.Status)
	res.RecoveryFiles = upd.RecoveryFiles
	res.Err = err
	return res
}

// Apply patches or unpatches all configured MCP client targets.
func Apply(ctx context.Context, opts Options) ([]TargetResult, error) {
	targets := opts.Targets
	if len(targets) == 0 {
		var err error
		targets, err = GlobalTargets()
		if err != nil {
			return nil, err
		}
	}

	results := make([]TargetResult, 0, len(targets))
	var errs []error

	for _, target := range targets {
		if strings.TrimSpace(target.Path) == "" {
			r := TargetResult{
				Target: target,
				Status: "skipped",
				Err:    fmt.Errorf("%s: %s", target.Name, "unresolved config path"),
			}
			results = append(results, r)
			continue
		}

		_, statErr := os.Lstat(target.Path)
		notExist := errors.Is(statErr, os.ErrNotExist)

		if opts.Remove && notExist {
			results = append(results, TargetResult{
				Target: target,
				Status: string(fileupdate.StatusUnchanged),
			})
			continue
		}
		if !opts.Remove && target.RequireExisting && notExist {
			results = append(results, TargetResult{
				Target: target,
				Status: "skipped",
			})
			continue
		}

		r := updateConfig(ctx, target, opts.BinPath, opts.Remove)
		results = append(results, r)
		if r.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", target.Name, r.Err))
		}
	}

	return results, errors.Join(errs...)
}

// UnpatchGlobalConfig removes ceo-kit / ceo-plugin entries from all default global targets.
func UnpatchGlobalConfig(ctx context.Context) ([]TargetResult, error) {
	targets, err := GlobalTargets()
	if err != nil {
		return nil, err
	}
	return Apply(ctx, Options{
		Remove:  true,
		Targets: targets,
	})
}
