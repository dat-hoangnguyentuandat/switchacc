// Reconstructed from ceo-kit.exe (.text 0x1401c4c60..0x1401c57a0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"switchacc/internal/company/software_room/virtualfs"
	"switchacc/internal/platform/fileupdate"
)

// FileSyncResult records the outcome of syncing a single context file.
type FileSyncResult struct {
	Name          string
	Path          string
	Status        string
	RecoveryFiles []string
	Err           error
}

// SyncResult summarizes a workspace AGENTS.md + CLAUDE.md synchronization pass.
type SyncResult struct {
	Root   string
	Status string
	Reason string
	Files  []FileSyncResult
}

// Warn writes a concise warning line to w when synchronization was incomplete or failed.
func (r SyncResult) Warn(w io.Writer) {
	if w == nil {
		return
	}
	if r.Status == "updated" || r.Status == "unchanged" || r.Status == "" {
		return
	}
	reason := strings.TrimSpace(r.Reason)
	if reason == "" {
		var parts []string
		for _, f := range r.Files {
			if f.Err != nil {
				parts = append(parts, fmt.Sprintf("%s: %v", f.Name, f.Err))
			}
		}
		reason = strings.Join(parts, "; ")
	}
	_, _ = fmt.Fprintf(w, "context_sync=%s: context has not been fully updated: %s\n", r.Status, reason)
}

// SyncWorkspace resolves and updates AGENTS.md and CLAUDE.md in dir.
func SyncWorkspace(ctx context.Context, dir string, catalog *virtualfs.Catalog) SyncResult {
	root, reason := ResolveWorkspace(dir)
	if reason != "" {
		return SyncResult{
			Status: "skipped",
			Reason: "workspace_unresolved: " + reason,
		}
	}
	return syncWorkspace(ctx, root, catalog)
}

func syncWorkspace(ctx context.Context, root string, catalog *virtualfs.Catalog) SyncResult {
	res := SyncResult{
		Root:   root,
		Status: "failed",
	}
	if reason := validateRoot(root); reason != "" {
		res.Status = "skipped"
		res.Reason = "workspace_unresolved: " + reason
		return res
	}

	block := RenderManagedBlock(catalog)
	fileNames := []string{"AGENTS.md", "CLAUDE.md"}
	paths := []string{
		filepath.Join(root, "AGENTS.md"),
		filepath.Join(root, "CLAUDE.md"),
	}

	// Preflight check both files before mutating either.
	for i, p := range paths {
		_, err := fileupdate.Update(ctx, p, func(existing []byte, existed bool) ([]byte, bool, error) {
			_, _, upErr := UpsertManagedBlock(existing, block)
			return existing, false, upErr
		})
		if err != nil {
			res.Reason = fmt.Sprintf("preflight %s: %v", fileNames[i], err)
			return res
		}
	}

	updatedCount := 0
	unchangedCount := 0
	failedCount := 0

	for i, p := range paths {
		upd, err := fileupdate.Update(ctx, p, func(existing []byte, existed bool) ([]byte, bool, error) {
			return UpsertManagedBlock(existing, block)
		})
		fr := FileSyncResult{
			Name:          fileNames[i],
			Path:          p,
			Status:        string(upd.Status),
			RecoveryFiles: upd.RecoveryFiles,
			Err:           err,
		}
		res.Files = append(res.Files, fr)
		if err != nil {
			failedCount++
			if res.Reason == "" {
				res.Reason = err.Error()
			}
		} else if upd.Status == fileupdate.StatusCreated || upd.Status == fileupdate.StatusUpdated {
			updatedCount++
		} else {
			unchangedCount++
		}
	}

	switch {
	case failedCount == 0 && updatedCount > 0:
		res.Status = "updated"
	case failedCount == 0 && unchangedCount == len(paths):
		res.Status = "unchanged"
	case failedCount < len(paths):
		res.Status = "partial"
	default:
		res.Status = "failed"
	}
	return res
}
