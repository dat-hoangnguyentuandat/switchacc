// Reconstructed from switchacc.exe (.text 0x140bbd000..0x140bbdda0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	ceokitcli "switchacc/internal/company/software_room/cli"
	"switchacc/internal/company/software_room/provision"
	"switchacc/internal/core/version"
	"switchacc/internal/engines/antigravity/store"
	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/window"
	"switchacc/ui/webui"
	"switchacc/updater"
)

type platformDiagnostics struct {
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	Version         string `json:"version"`
	GitCommit       string `json:"git_commit"`
	InstallRoot     string `json:"install_root"`
	AntigravityRoot string `json:"antigravity_root"`
	CodexBrokerBin  string `json:"codex_broker_bin"`
	CeoKitBin       string `json:"ceo_kit_bin"`
	HasNativeWindow bool   `json:"has_native_window"`
}

func collectPlatformDiagnostics() platformDiagnostics {
	installRoot := paths.InstallRootDir()
	return platformDiagnostics{
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		Version:         version.Version,
		GitCommit:       version.GitCommit,
		InstallRoot:     installRoot,
		AntigravityRoot: store.GetDefaultRootStoreDir(),
		CodexBrokerBin:  paths.CodexBrokerBinaryPath(installRoot),
		CeoKitBin:       paths.CeoKitBinaryPath(installRoot),
		HasNativeWindow: window.GetMainHandle() != 0,
	}
}

func printPlatformDiagnostics(w io.Writer) error {
	if w == nil {
		w = os.Stdout
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(collectPlatformDiagnostics())
}

func runStartupArtifactCleanup() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	_ = updater.CleanupStartupArtifacts(exe, os.Getenv("LOCALAPPDATA"), version.Version)
}

func showStartupError(title, msg string) {
	window.ShowStartupError(title, msg)
}

func handleBrokerVersionFlag(args []string, stdout io.Writer) bool {
	if len(args) == 1 && strings.TrimSpace(args[0]) == "--broker-version" {
		if stdout == nil {
			stdout = os.Stdout
		}
		fmt.Fprintf(stdout, "codex-broker %s\n", version.Version)
		return true
	}
	return false
}

func main() {
	// Handle --broker-version before broker mode or GUI launch so self-fallback
	// staged switchacc.exe matches codex-broker.exe.
	if handleBrokerVersionFlag(os.Args[1:], os.Stdout) {
		return
	}

	// Broker sub-mode when launched with TCS_CODEX_BROKER_MODE=1
	if os.Getenv("TCS_CODEX_BROKER_MODE") == "1" {
		os.Exit(broker.RunMain(os.Args[1:]))
	}

	// Embedded CEO-Kit MCP & CLI sub-modes (single-binary execution)
	if len(os.Args) >= 2 {
		switch strings.ToLower(strings.TrimSpace(os.Args[1])) {
		case "mcp":
			os.Exit(ceokitcli.Execute([]string{"mcp"}, os.Stdin, os.Stdout, os.Stderr))
		case "ceo-kit":
			os.Exit(ceokitcli.Execute(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
		case "init", "ceo", "system-architect", "engineer", "coder", "qa", "supervisor", "planner", "release", "provision-install", "provision-uninstall":
			os.Exit(ceokitcli.Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
		case "--version":
			fmt.Fprintln(os.Stdout, version.GetBuildInfo())
			return
		case "--probe-platform":
			if err := printPlatformDiagnostics(os.Stdout); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}

	instanceLock, acquired := webui.TryAcquireSingleInstance("switchacc")
	if !acquired {
		os.Exit(0)
	}
	defer instanceLock.Release()

	go runStartupArtifactCleanup()
	provision.SelfHealAsync(context.Background())

	if err := webui.Run(); err != nil {
		showStartupError("switchacc - Startup Error", err.Error())
		os.Exit(1)
	}

	_ = time.Second
}
