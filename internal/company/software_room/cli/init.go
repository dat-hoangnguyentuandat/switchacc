// Reconstructed from ceo-kit.exe (.text 0x1401f94c0..0x1401fa460)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"switchacc/internal/company/software_room/aicontext"
)

func runInit(args []string, out, errOut io.Writer) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(errOut, "Expected: ceo-kit init (no extra arguments)")
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error resolving current directory: %v\n", err)
		return 1
	}

	cat, err := getCatalog()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error loading commands catalog: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	_ = aicontext.RenderManagedBlock(cat)
	res, initErr := aicontext.InitWorkspace(ctx, cwd, cat)
	return writeInitResult(res, initErr, out, errOut)
}

func initSummary(res aicontext.InitResult) string {
	var b strings.Builder
	if res.WorkspaceRoot != "" {
		_, _ = fmt.Fprintf(&b, "  Workspace: %s\n", res.WorkspaceRoot)
	}
	_, _ = fmt.Fprintf(&b, "  Git Repo:  %s\n", res.GitStatus)
	_, _ = fmt.Fprintf(&b, "  %-9s %s (%s)\n", "Gitignore", ".gitignore", res.Gitignore)
	for _, f := range res.Files {
		base := filepath.Base(f.Path)
		if base == "." || base == "" {
			base = f.Name
		}
		_, _ = fmt.Fprintf(&b, "  %-9s %s (%s)\n", "Context", base, f.Status)
		for _, rec := range f.RecoveryFiles {
			_, _ = fmt.Fprintf(&b, "    Recovery: %s\n", rec)
		}
	}
	if res.Error != "" {
		_, _ = fmt.Fprintf(&b, "    Error: %s\n", res.Error)
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(&b, "  Warning: %s\n", w)
	}
	return b.String()
}

func writeInitText(w io.Writer, text string) error {
	_, err := io.WriteString(w, text)
	return err
}

func writeInitResult(res aicontext.InitResult, initErr error, out, errOut io.Writer) int {
	if initErr != nil {
		header := fmt.Sprintf("Initialization failed: status=%s stage=%s: %s\n", res.Status, res.Stage, initErr.Error())
		summary := initSummary(res)
		body := header + summary
		if res.Status == "partial" {
			body += "Completed changes were retained; resolve the error before retrying.\n"
		}
		if err := writeInitText(errOut, body); err != nil {
			_ = writeInitText(errOut, "Diagnostic output failed: "+err.Error()+"\n")
		}
		return 1
	}

	summary := initSummary(res)
	if err := writeInitText(out, "CEO-Kit AI Context initialized successfully:\n"+summary); err != nil {
		_ = writeInitText(errOut, "Initialization changes completed, but result output failed: "+err.Error()+"\n")
		return 1
	}

	for _, w := range res.Warnings {
		if err := writeInitText(errOut, fmt.Sprintf("Warning: %s\n", w)); err != nil {
			_ = writeInitText(errOut, "Initialization changes completed, but warning output failed: "+err.Error()+"\n")
			return 1
		}
	}
	return 0
}
