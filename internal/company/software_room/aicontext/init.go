// Reconstructed from ceo-kit.exe (.text 0x1401b9ca0..0x1401baae0, 0x1401c67c0..0x1401c8280)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"context"
	"fmt"
	"path/filepath"

	"switchacc/internal/company/software_room/virtualfs"
	"switchacc/internal/platform/fileupdate"
)

// InitFileState records the git tracking and update status of a single context file.
type InitFileState struct {
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	Tracking      string   `json:"tracking"`
	Status        string   `json:"status"`
	RecoveryFiles []string `json:"recovery_files,omitempty"`
}

// InitResult summarizes the outcome of InitWorkspace.
type InitResult struct {
	Status        string          `json:"status"`
	Stage         string          `json:"stage"`
	WorkspaceRoot string          `json:"workspace_root"`
	GitStatus     string          `json:"git_status"`
	Gitignore     string          `json:"gitignore"`
	Files         []InitFileState `json:"files"`
	Warnings      []string        `json:"warnings,omitempty"`
	Error         string          `json:"error,omitempty"`
}

// InitWorkspace initializes or updates Git, .gitignore, AGENTS.md, and CLAUDE.md for dir.
func InitWorkspace(ctx context.Context, dir string, catalog *virtualfs.Catalog) (InitResult, error) {
	return initWorkspace(ctx, dir, catalog)
}

func initWorkspace(ctx context.Context, dir string, catalog *virtualfs.Catalog) (InitResult, error) {
	res := InitResult{
		Status:    "failed",
		Stage:     "resolve",
		GitStatus: "not_run",
		Gitignore: "not_run",
		Files: []InitFileState{
			{Name: "AGENTS.md", Tracking: "unknown", Status: "not_run"},
			{Name: "CLAUDE.md", Tracking: "unknown", Status: "not_run"},
		},
	}

	gitRunner, err := newInitGit()
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	root, hasGit, err := resolveInitRoot(dir, gitRunner)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.WorkspaceRoot = root
	res.Files[0].Path = filepath.Join(root, "AGENTS.md")
	res.Files[1].Path = filepath.Join(root, "CLAUDE.md")

	guard, err := initRootGuard(root)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	lockPath := filepath.Join(root, ".ceo-init-workspace")
	err = fileupdate.WithLock(ctx, lockPath, func() error {
		if err := guard(); err != nil {
			return err
		}
		recheckRoot, recheckHasGit, err := resolveInitRoot(root, gitRunner)
		if err != nil {
			return err
		}
		if !sameInitPathForOS(recheckRoot, root, "windows") {
			return fmt.Errorf("workspace_changed during init")
		}
		hasGit = recheckHasGit

		res.Stage = "preflight"
		block := RenderManagedBlock(catalog)

		// Preflight .gitignore and both context files before mutating.
		if _, err := fileupdate.Update(ctx, filepath.Join(root, ".gitignore"), func(existing []byte, existed bool) ([]byte, bool, error) {
			if err := validateInitIgnore(existing); err != nil {
				return nil, false, err
			}
			return existing, false, nil
		}); err != nil {
			return fmt.Errorf("preflight %s: %w", ".gitignore", err)
		}
		for _, f := range res.Files {
			if _, err := fileupdate.Update(ctx, f.Path, func(existing []byte, existed bool) ([]byte, bool, error) {
				_, _, upErr := UpsertManagedBlock(existing, block)
				return existing, false, upErr
			}); err != nil {
				return fmt.Errorf("preflight %s: %w", f.Name, err)
			}
		}

		res.Stage = "git"
		if !hasGit {
			if _, err := gitRunner.run(ctx, root, nil, "init"); err != nil {
				return fmt.Errorf("git init (metadata may remain): %w", err)
			}
			res.GitStatus = "initialized"
		} else {
			res.GitStatus = "existing"
		}
		if err := gitRunner.verifyRoot(root); err != nil {
			return err
		}

		for i := range res.Files {
			tracked, err := gitRunner.tracked(root, res.Files[i].Name)
			if err != nil {
				return err
			}
			if tracked {
				res.Files[i].Tracking = "tracked"
				res.Warnings = append(res.Warnings, res.Files[i].Name+" is already tracked; .gitignore will not hide its changes. The index is unchanged.")
			} else {
				res.Files[i].Tracking = "untracked"
			}
		}

		res.Stage = "gitignore"
		giRes, err := ensureInitIgnore(ctx, root, gitRunner, []string{"AGENTS.md", "CLAUDE.md"})
		res.Gitignore = string(giRes.Status)
		if err != nil {
			return err
		}
		if err := verifyInitIgnore(root, gitRunner, []string{"AGENTS.md", "CLAUDE.md"}); err != nil {
			return err
		}

		res.Stage = "context"
		syncRes := syncWorkspace(ctx, root, catalog)
		for i, sf := range syncRes.Files {
			if i < len(res.Files) {
				res.Files[i].Status = sf.Status
				res.Files[i].RecoveryFiles = sf.RecoveryFiles
			}
		}
		if syncRes.Status != "updated" && syncRes.Status != "unchanged" {
			return fmt.Errorf("context sync incomplete: %s (%s)", syncRes.Status, syncRes.Reason)
		}

		res.Stage = "verify"
		if err := guard(); err != nil {
			return err
		}
		if err := gitRunner.verifyRoot(root); err != nil {
			return err
		}
		if err := verifyInitIgnore(root, gitRunner, []string{"AGENTS.md", "CLAUDE.md"}); err != nil {
			return err
		}
		for _, f := range res.Files {
			if _, err := fileupdate.Update(ctx, f.Path, func(existing []byte, existed bool) ([]byte, bool, error) {
				_, changed, upErr := UpsertManagedBlock(existing, block)
				if upErr != nil {
					return nil, false, upErr
				}
				if changed {
					return nil, false, fmt.Errorf("context_changed: %s", f.Name)
				}
				return existing, false, nil
			}); err != nil {
				return err
			}
		}

		res.Status = "success"
		res.Stage = "complete"
		return nil
	})
	if err != nil {
		res.Error = err.Error()
		if res.GitStatus == "initialized" || res.Gitignore == "created" || res.Gitignore == "updated" {
			res.Status = "partial"
		} else {
			res.Status = "failed"
		}
	}
	return res, err
}

func verifyInitIgnore(root string, gitRunner *initGit, names []string) error {
	for _, name := range names {
		ignored, err := gitRunner.ignored(root, name)
		if err != nil {
			return fmt.Errorf("verify ignore %s: %w", name, err)
		}
		if !ignored {
			return fmt.Errorf("ignore_not_effective: %s (expected root .gitignore)", name)
		}
	}
	return nil
}
