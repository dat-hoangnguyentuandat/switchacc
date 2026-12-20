// Reconstructed from ceo-kit.exe (.text 0x1401bda80..0x1401c00a0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

//go:embed instructions.md
var embeddedInstructions []byte

// ExportMCPInstructions writes the embedded MCP instructions.md to each detected target.
func ExportMCPInstructions(targets []InstructionTarget, out io.Writer) error {
	if len(embeddedInstructions) == 0 {
		return fmt.Errorf("embedded instructions payload is empty")
	}

	var errs []error
	for _, target := range targets {
		if !target.Detected {
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions skipped (not detected)\n", target.Name)
			}
			continue
		}
		if strings.TrimSpace(target.Path) == "" {
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions skipped (unresolved path)\n", target.Name)
			}
			continue
		}

		dir := filepath.Dir(target.Path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			wrapped := fmt.Errorf("%s: create directory %s: %w", target.Name, dir, err)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
			}
			errs = append(errs, wrapped)
			continue
		}

		if existing, err := os.ReadFile(target.Path); err == nil && bytes.Equal(existing, embeddedInstructions) {
			cleanupLegacySiblingMCPInstructionsDir(dir)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions unchanged %s\n", target.Name, target.Path)
			}
			continue
		}

		tmpPath := target.Path + ".tmp"
		if err := os.WriteFile(tmpPath, embeddedInstructions, 0o644); err != nil {
			wrapped := fmt.Errorf("%s: write temp instructions %s: %w", target.Name, tmpPath, err)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
			}
			errs = append(errs, wrapped)
			continue
		}

		if err := os.Rename(tmpPath, target.Path); err != nil {
			_ = os.Remove(target.Path)
			if retryErr := os.Rename(tmpPath, target.Path); retryErr != nil {
				_ = os.Remove(tmpPath)
				wrapped := fmt.Errorf("%s: replace instructions %s: %w", target.Name, target.Path, retryErr)
				if out != nil {
					_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
				}
				errs = append(errs, wrapped)
				continue
			}
		}

		written, err := os.ReadFile(target.Path)
		if err != nil || !bytes.Equal(written, embeddedInstructions) {
			wrapped := fmt.Errorf("%s: verification failed after write: %s", target.Name, target.Path)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
			}
			errs = append(errs, wrapped)
			continue
		}

		cleanupLegacySiblingMCPInstructionsDir(dir)
		if out != nil {
			_, _ = fmt.Fprintf(out, "%s: instructions installed %s\n", target.Name, target.Path)
		}
	}

	return errors.Join(errs...)
}

func cleanupLegacySiblingMCPInstructionsDir(targetDir string) {
	if !strings.EqualFold(filepath.Base(targetDir), "ceo-kit") {
		return
	}
	legacyDir := filepath.Join(filepath.Dir(targetDir), "ceo-plugin")
	info, err := os.Lstat(legacyDir)
	if err != nil || !info.IsDir() {
		return
	}
	legacyFile := filepath.Join(legacyDir, "instructions.md")
	if fi, err := os.Lstat(legacyFile); err == nil && fi.Mode().IsRegular() {
		_ = os.Remove(legacyFile)
	}
	if entries, err := os.ReadDir(legacyDir); err == nil && len(entries) == 0 {
		_ = os.Remove(legacyDir)
	}
}

// RemoveMCPInstructions deletes exported instructions.md files and empty ceo-kit directories.
func RemoveMCPInstructions(targets []InstructionTarget, out io.Writer) error {
	var errs []error
	for _, target := range targets {
		if strings.TrimSpace(target.Path) == "" {
			continue
		}
		info, err := os.Stat(target.Path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				cleanupLegacySiblingMCPInstructionsDir(filepath.Dir(target.Path))
				continue
			}
			wrapped := fmt.Errorf("%s: inspect instructions %s: %w", target.Name, target.Path, err)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
			}
			errs = append(errs, wrapped)
			continue
		}
		if !info.Mode().IsRegular() {
			wrapped := fmt.Errorf("%s: refusing to remove non-regular file: %s", target.Name, target.Path)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
			}
			errs = append(errs, wrapped)
			continue
		}
		if err := os.Remove(target.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			wrapped := fmt.Errorf("%s: remove instructions %s: %w", target.Name, target.Path, err)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s: instructions failed %s %v\n", target.Name, target.Path, wrapped)
			}
			errs = append(errs, wrapped)
			continue
		}
		if out != nil {
			_, _ = fmt.Fprintf(out, "%s: instructions removed %s\n", target.Name, target.Path)
		}

		dir := filepath.Dir(target.Path)
		if strings.EqualFold(filepath.Base(dir), "ceo-kit") {
			if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
				if rmErr := os.Remove(dir); rmErr == nil && out != nil {
					_, _ = fmt.Fprintf(out, "%s: empty directory removed %s\n", target.Name, dir)
				}
			}
		}
		cleanupLegacySiblingMCPInstructionsDir(dir)
	}
	return errors.Join(errs...)
}
