// Reconstructed from ceo-kit.exe (.text 0x1401f4dc0..0x1401f6a60)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"switchacc/internal/company/software_room/aicontext"
	"switchacc/internal/company/software_room/assets"
	"switchacc/internal/company/software_room/mcpserver"
	"switchacc/internal/company/software_room/provision"
	"switchacc/internal/company/software_room/virtualfs"
	"switchacc/internal/core/version"
)

var (
	assetTreeOnce sync.Once
	assetTreeVal  *virtualfs.VirtualAssetTree
	assetTreeErr  error

	catalogOnce sync.Once
	catalogVal  *virtualfs.Catalog
	catalogErr  error
)

func getAssetTree() (*virtualfs.VirtualAssetTree, error) {
	assetTreeOnce.Do(func() {
		assetTreeVal, assetTreeErr = virtualfs.NewTreeFromFS(assets.FS)
	})
	return assetTreeVal, assetTreeErr
}

func getCatalog() (*virtualfs.Catalog, error) {
	catalogOnce.Do(func() {
		tree, err := getAssetTree()
		if err != nil {
			catalogErr = err
			return
		}
		catalogVal, catalogErr = virtualfs.BuildCatalog(tree, assets.Descriptions)
	})
	return catalogVal, catalogErr
}

// Execute is the main entrypoint for ceo-kit CLI and stdio MCP server.
func Execute(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) > 0 && !strings.EqualFold(strings.TrimSpace(args[0]), "mcp") {
		return runCLI(args, out, errOut)
	}

	tree, err := getAssetTree()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error loading embedded assets: %v\n", err)
		return 1
	}
	cat, _ := getCatalog()
	srv := mcpserver.NewServer(tree, cat, in, out, errOut)
	if err := srv.Serve(context.Background()); err != nil {
		_, _ = fmt.Fprintf(errOut, "MCP server error: %v\n", err)
		return 1
	}
	return 0
}

func runCLI(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		return 0
	}

	cmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch cmd {
	case "provision-install", "provision-uninstall":
		return runProvision(cmd, args[1:], out, errOut)
	case "help", "--help", "-h":
		return runHelp(args[1:], out, errOut)
	case "version", "--version", "-v":
		_, _ = io.WriteString(out, "ceo-kit "+version.Version+"\n")
		return 0
	case "init":
		if len(args) > 1 && isHelpToken(args[1]) {
			return runHelp([]string{"init"}, out, errOut)
		}
		return runInit(args[1:], out, errOut)
	}

	if len(args) >= 2 && isHelpToken(args[1]) {
		return runHelp([]string{args[0]}, out, errOut)
	}

	tree, err := getAssetTree()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error loading embedded assets: %v\n", err)
		return 1
	}

	if len(args) == 1 {
		entry, ok := tree.GetSkill(args[0])
		if !ok {
			if hint := virtualfs.RemovedRoleHint(args[0]); hint != "" {
				_, _ = fmt.Fprintf(errOut, "%s\n", hint)
				return 1
			}
			_, _ = fmt.Fprintf(errOut, "Unknown role or command: %q\n\n", args[0])
			_ = printUsage(errOut)
			return 1
		}
		return outputAsset(entry, out, errOut)
	}

	if len(args) == 2 {
		ref := strings.TrimSpace(args[1])
		entry, ok := tree.GetReference(args[0], ref)
		if !ok {
			if hint := virtualfs.RemovedRoleHint(args[0]); hint != "" {
				_, _ = fmt.Fprintf(errOut, "%s\n", hint)
				return 1
			}
			if hint := virtualfs.RemovedReferenceHint(args[0], ref); hint != "" {
				_, _ = fmt.Fprintf(errOut, "%s\n", hint)
				return 1
			}
			_, _ = fmt.Fprintf(errOut, "Reference %q not found for role %q.\n\n", ref, args[0])
			_ = printUsage(errOut)
			return 1
		}
		return outputAsset(entry, out, errOut)
	}

	_, _ = fmt.Fprintln(errOut, "Too many arguments.")
	_ = printUsage(errOut)
	return 1
}

func runProvision(cmd string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var rootDir string
	var quiet bool
	fs.StringVar(&rootDir, "root", "", "Installation root directory")
	fs.BoolVar(&quiet, "quiet", false, "Suppress progress output")

	if err := fs.Parse(args); err != nil {
		_, _ = fmt.Fprintf(errOut, "Invalid %s arguments: %v (expected [--root <dir>] [--quiet])\n", cmd, err)
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(errOut, "Expected %s [--root <dir>] [--quiet]; extra arguments are not allowed.\n", cmd)
		return 2
	}

	rootSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "root" {
			rootSet = true
		}
	})
	if rootSet && strings.TrimSpace(rootDir) == "" {
		_, _ = fmt.Fprintf(errOut, "Flag --root in %s must not be empty.\n", cmd)
		return 2
	}

	var logOut io.Writer = out
	if quiet {
		logOut = io.Discard
	}

	opts := provision.Options{
		InstallRoot: strings.TrimSpace(rootDir),
		Out:         logOut,
	}

	var err error
	if cmd == "provision-uninstall" {
		err = provision.Uninstall(context.Background(), opts)
	} else {
		err = provision.InstallOrSync(context.Background(), opts)
	}
	if err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}

func isHelpToken(tok string) bool {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "help", "--help", "-h":
		return true
	default:
		return false
	}
}

func runHelp(args []string, out, errOut io.Writer) int {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		if err := printUsage(out); err != nil {
			_, _ = fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}

	topic := strings.TrimSpace(args[0])
	if strings.EqualFold(topic, "init") {
		text := "CEO-Kit Workspace Initialization\n\n" +
			"Usage:\n  ceo-kit init\n\n" +
			"Initializes or updates Git, root .gitignore (/AGENTS.md, /CLAUDE.md), and the managed CEO-Kit block in AGENTS.md and CLAUDE.md.\n"
		if err := writeHelp(out, text); err != nil {
			_, _ = fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}

	if err := printLaneUsage(out, topic); err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}

func syncContext(ctx context.Context, root string) aicontext.SyncResult {
	cat, err := getCatalog()
	if err != nil {
		return aicontext.SyncResult{
			Status: "failed",
			Reason: err.Error(),
		}
	}
	return aicontext.SyncWorkspace(ctx, root, cat)
}

func outputAsset(entry *virtualfs.AssetEntry, out, errOut io.Writer) int {
	if cwd, err := os.Getwd(); err == nil {
		if root, reason := aicontext.ResolveWorkspace(cwd); reason != "" {
			res := aicontext.SyncResult{Status: "skipped", Reason: reason}
			res.Warn(errOut)
		} else {
			res := syncContext(context.Background(), root)
			res.Warn(errOut)
		}
	}
	if _, err := io.WriteString(out, entry.Content); err != nil {
		_, _ = fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}
