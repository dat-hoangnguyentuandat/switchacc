// Reconstructed from switchacc.exe (switchacc/cmd/switcher/gpu_prefer_windows.go)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package main

// Exported hints on Windows requesting the discrete/high-performance GPU when available
// (NvOptimusEnablement / AmdPowerXpressRequestHighPerformance are declared in CGO builds;
// kept cleanly portable in pure Go mode).
const (
	nvOptimusEnablement                  uint32 = 1
	amdPowerXpressRequestHighPerformance uint32 = 1
)
