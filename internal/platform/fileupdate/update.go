// Reconstructed from ceo-kit.exe (.text 0x14011af40..0x14011c740)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package fileupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Status describes the outcome of a file update operation.
type Status string

const (
	StatusCreated          Status = "created"
	StatusUpdated          Status = "updated"
	StatusUnchanged        Status = "unchanged"
	StatusFailed           Status = "failed"
	StatusRecoveryRequired Status = "recovery_required"
)

// Result summarizes the outcome of Update.
type Result struct {
	Path          string
	Status        Status
	RecoveryFiles []string
}

// TransformFunc transforms existing file content into new content.
// Returning changed=false skips writing the file.
type TransformFunc func(existing []byte, existed bool) (next []byte, changed bool, err error)

var openReadOnly = func(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY, 0)
}

func read(path string) ([]byte, os.FileInfo, bool, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, false, nil
		}
		return nil, nil, false, err
	}
	if err := rejectReparse(path); err != nil {
		return nil, nil, false, err
	}
	if !linfo.Mode().IsRegular() {
		return nil, nil, false, fmt.Errorf("not a regular file: %s", path)
	}
	f, err := openReadOnly(path)
	if err != nil {
		return nil, nil, false, err
	}
	defer f.Close()

	finfo, err := f.Stat()
	if err != nil {
		return nil, nil, false, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, nil, false, fmt.Errorf("refusing changed or non-regular file: %s", path)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, false, err
	}
	return data, finfo, true, nil
}

// Update atomically updates path under a cross-process lock using transform.
func Update(ctx context.Context, path string, transform TransformFunc) (Result, error) {
	canon, err := canonicalPath(path)
	res := Result{
		Path:   canon,
		Status: StatusFailed,
	}
	if err != nil {
		return res, err
	}

	err = WithLock(ctx, canon, func() error {
		before, beforeInfo, existed, readErr := read(canon)
		if readErr != nil {
			return fmt.Errorf("read %s: %w", canon, readErr)
		}

		next, changed, trErr := transform(before, existed)
		if trErr != nil {
			return fmt.Errorf("transform %s: %w", canon, trErr)
		}
		if !changed || (existed && bytes.Equal(before, next)) {
			res.Status = StatusUnchanged
			return nil
		}

		dir := filepath.Dir(canon)
		tmp, err := os.CreateTemp(dir, ".ceo-update-*")
		if err != nil {
			return fmt.Errorf("stage %s: %w", canon, err)
		}
		tmpPath := tmp.Name()
		cleanupTmp := true
		defer func() {
			if cleanupTmp {
				_ = os.Remove(tmpPath)
			}
		}()

		if existed {
			if err := preservePermissions(canon, tmpPath); err != nil {
				_ = tmp.Close()
				return fmt.Errorf("stage permissions %s: %w", canon, err)
			}
		}
		if _, err := tmp.Write(next); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("stage %s: %w", canon, err)
		}
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("stage %s: %w", canon, err)
		}
		if err := tmp.Close(); err != nil {
			return fmt.Errorf("stage %s: %w", canon, err)
		}

		current, currentInfo, currentExists, reReadErr := read(canon)
		if reReadErr != nil {
			return fmt.Errorf("read %s: %w", canon, reReadErr)
		}
		if currentExists != existed || (existed && (!os.SameFile(beforeInfo, currentInfo) || !bytes.Equal(before, current))) {
			return fmt.Errorf("conflict: %s changed during update", canon)
		}

		recovery, repErr := replace(canon, tmpPath, existed)
		if repErr != nil {
			if len(recovery) > 0 {
				res.Status = StatusRecoveryRequired
				res.RecoveryFiles = recovery
				cleanupTmp = false
			}
			return fmt.Errorf("replace %s: %w", canon, repErr)
		}
		cleanupTmp = false
		if existed {
			res.Status = StatusUpdated
		} else {
			res.Status = StatusCreated
		}
		return nil
	})
	return res, err
}
