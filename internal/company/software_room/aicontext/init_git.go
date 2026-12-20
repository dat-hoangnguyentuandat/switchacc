// Reconstructed from ceo-kit.exe (.text 0x1401baae0..0x1401bbd40)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package aicontext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const initGitTimeout = 15 * time.Second

type initGitError struct {
	ExitCode int
	Stderr   string
}

func (e *initGitError) Error() string {
	return fmt.Sprintf("git exit %d: %s", e.ExitCode, e.Stderr)
}

type initGit struct {
	run func(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error)
}

func newInitGit() (*initGit, error) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return nil, fmt.Errorf("git_not_found: %w", err)
	}
	env := initGitEnv(os.Environ())
	return &initGit{
		run: func(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
			runCtx, cancel := context.WithTimeout(ctx, initGitTimeout)
			defer cancel()

			fullArgs := append([]string{"-C", dir}, args...)
			cmd := exec.CommandContext(runCtx, gitBin, fullArgs...)
			cmd.Env = env
			if stdin != nil {
				cmd.Stdin = bytes.NewReader(stdin)
			}
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			err := cmd.Run()
			if err != nil {
				if runCtx.Err() != nil {
					return nil, fmt.Errorf("git cancelled/timeout: %w", runCtx.Err())
				}
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					msg := strings.TrimSpace(stderr.String())
					if len(msg) > 512 {
						msg = msg[:512] + " (truncated)"
					}
					return stdout.Bytes(), &initGitError{
						ExitCode: exitErr.ExitCode(),
						Stderr:   msg,
					}
				}
				return nil, fmt.Errorf("git execution: %w", err)
			}
			return stdout.Bytes(), nil
		},
	}, nil
}

func initGitEnv(base []string) []string {
	const stripList = "GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_CONFIG GIT_CONFIG_PARAMETERS GIT_CONFIG_COUNT GIT_DIR GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_WORK_TREE GIT_COMMON_DIR GIT_NAMESPACE GIT_SUPER_PREFIX"
	strip := make(map[string]struct{})
	for _, k := range strings.Fields(stripList) {
		strip[k] = struct{}{}
	}

	out := make([]string, 0, len(base)+5)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(k)
		if _, drop := strip[upper]; drop {
			continue
		}
		if strings.HasPrefix(upper, "GIT_CONFIG_KEY_") || strings.HasPrefix(upper, "GIT_CONFIG_VALUE_") {
			continue
		}
		out = append(out, kv)
	}
	out = append(out,
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"LC_ALL=C",
		"LANGUAGE=C",
	)
	return out
}

func (g *initGit) repository(dir string) (bool, error) {
	out, err := g.run(context.Background(), dir, nil, "rev-parse", "--is-bare-repository", "--is-inside-git-dir")
	if err != nil {
		var ge *initGitError
		if errors.As(err, &ge) && strings.Contains(strings.ToLower(ge.Stderr), "not a git repository") {
			return false, nil
		}
		return false, err
	}
	fields := strings.Fields(string(out))
	if len(fields) >= 2 && (fields[0] == "true" || fields[1] == "true") {
		return false, fmt.Errorf("unsupported_repository: bare repository or Git metadata directory")
	}
	return true, nil
}

func (g *initGit) verifyRoot(root string) error {
	inRepo, err := g.repository(root)
	if err != nil {
		return err
	}
	if !inRepo {
		return fmt.Errorf("invalid_repository: %s", root)
	}
	out, err := g.run(context.Background(), root, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	top, err := canonicalInitDir(strings.TrimSpace(string(out)))
	if err != nil {
		return err
	}
	if !sameInitPathForOS(top, root, "windows") {
		return fmt.Errorf("repository_root_mismatch: %s", top)
	}
	return nil
}

func (g *initGit) tracked(root, name string) (bool, error) {
	out, err := g.run(context.Background(), root, nil, "ls-files", "-z", "--", ":(literal)"+name)
	if err != nil {
		return false, err
	}
	return len(bytes.TrimSpace(out)) > 0, nil
}

func (g *initGit) ignored(root, name string) (bool, error) {
	out, err := g.run(context.Background(), root, []byte(name+"\x00"), "check-ignore", "--no-index", "-v", "-z", "--stdin")
	if err != nil {
		var ge *initGitError
		if errors.As(err, &ge) && ge.ExitCode == 1 {
			return false, nil
		}
		return false, err
	}
	parts := bytes.Split(out, []byte{0})
	if len(parts) < 4 {
		return false, fmt.Errorf("invalid check-ignore response for %s", name)
	}
	source := string(parts[0])
	pattern := string(parts[2])
	if source == "" || strings.HasPrefix(pattern, "!") {
		return false, nil
	}
	srcPath := source
	if !filepath.IsAbs(srcPath) {
		srcPath = filepath.Join(root, srcPath)
	}
	expected := filepath.Join(root, ".gitignore")
	return sameInitPathForOS(srcPath, expected, "windows"), nil
}
