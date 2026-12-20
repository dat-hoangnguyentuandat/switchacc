// Reconstructed from codex-broker.exe (.text 0x140205ac0..0x140205e80)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package main

import (
	"fmt"
	"io"
	"os"

	"switchacc/internal/core/version"
	"switchacc/internal/engines/codex/broker"
)

func runCLI(args []string, env []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = os.Stdout
	}
	if len(args) == 1 && args[0] == "--broker-version" {
		fmt.Fprintf(stdout, "codex-broker %s\n", version.Version)
		return 0
	}
	if len(args) == 1 && args[0] == "--version" && !broker.HasBrokerRuntimeEnv(env) {
		fmt.Fprintf(stdout, "codex-broker %s\n", version.Version)
		return 0
	}
	return broker.RunMainWithEnv(args, env, stdin, stdout, stderr)
}

func main() {
	os.Exit(runCLI(os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
