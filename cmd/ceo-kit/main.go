// Reconstructed from ceo-kit.exe (.text 0x1401fa5c0..0x1401fa660)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package main

import (
	"os"

	"switchacc/internal/company/software_room/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
