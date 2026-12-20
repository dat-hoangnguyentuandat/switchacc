// Reconstructed from ceo-kit.exe (.text 0x1401bbd40..0x1401bc1c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"switchacc/internal/platform/fileupdate"
)

func validateInitIgnore(data []byte) error {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return fmt.Errorf("unsupported_gitignore_encoding: expected UTF-8")
	}
	return nil
}

func ensureInitIgnore(ctx context.Context, root string, gitRunner *initGit, names []string) (fileupdate.Result, error) {
	gitignorePath := filepath.Join(root, ".gitignore")
	return fileupdate.Update(ctx, gitignorePath, func(existing []byte, existed bool) ([]byte, bool, error) {
		if err := validateInitIgnore(existing); err != nil {
			return nil, false, err
		}

		var missing []string
		for _, name := range names {
			ignored, err := gitRunner.ignored(root, name)
			if err != nil {
				return nil, false, err
			}
			if !ignored {
				missing = append(missing, "/"+name)
			}
		}
		if len(missing) == 0 {
			return existing, false, nil
		}

		useCRLF := bytes.Index(existing, []byte("\r\n")) >= 0
		eol := "\n"
		if useCRLF {
			eol = "\r\n"
		}

		var b strings.Builder
		b.Write(existing)
		if len(existing) > 0 && existing[len(existing)-1] != '\n' {
			b.WriteString(eol)
		}
		if len(existing) > 0 {
			b.WriteString(eol)
		}
		b.WriteString("# AI Context (ceo-kit)" + eol)
		for _, rule := range missing {
			b.WriteString(rule + eol)
		}
		return []byte(b.String()), true, nil
	})
}
