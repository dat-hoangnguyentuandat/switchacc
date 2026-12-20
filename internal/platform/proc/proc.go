package proc

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ProcessInfo describes a running process.
type ProcessInfo struct {
	PID         int
	ParentPID   int
	ExeName     string
	ExePath     string
	CommandLine string
	StartNano   int64
}

// ProcessStamp uniquely identifies a process instance by PID and creation timestamp.
type ProcessStamp struct {
	PID       int
	StartNano int64
}

// ProcessTree tracks a spawned process and its descendants for clean teardown.
type ProcessTree struct {
	mu       sync.Mutex
	closed   bool
	pid      int
	platform processTreePlatform
}

// FindProcesses returns running processes whose executable name contains filter (case-insensitive),
// or all processes when filter is empty.
func FindProcesses(filter string) ([]ProcessInfo, error) {
	return findProcessesPlatform(strings.TrimSpace(filter))
}

// IsAlive reports whether the process with the given PID is still running.
func IsAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return isAlivePlatform(pid)
}

// GetProcessStamp returns the PID and creation timestamp of a live process.
func GetProcessStamp(pid int) (ProcessStamp, bool) {
	if pid <= 0 {
		return ProcessStamp{}, false
	}
	return getProcessStampPlatform(pid)
}

// MatchesStamp reports whether stamp still refers to the same live process instance.
func MatchesStamp(stamp ProcessStamp) bool {
	if stamp.PID <= 0 {
		return false
	}
	cur, ok := getProcessStampPlatform(stamp.PID)
	if !ok {
		return false
	}
	if stamp.StartNano > 0 && cur.StartNano > 0 && cur.StartNano != stamp.StartNano {
		return false
	}
	return true
}

// DiscoverLoopbackPorts returns sorted TCP ports listening on loopback or unspecified addresses for pid.
func DiscoverLoopbackPorts(pid int) ([]int, error) {
	if pid <= 0 {
		return nil, errors.New("invalid PID")
	}
	return discoverLoopbackPortsPlatform(pid)
}

// TerminatePID forcefully terminates the process with the given PID.
func TerminatePID(ctx context.Context, pid int) error {
	if pid <= 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return terminatePIDPlatform(ctx, pid)
}

// TerminatePIDWithDescendants forcefully terminates pid and its eligible descendant processes.
func TerminatePIDWithDescendants(ctx context.Context, pid int) error {
	if pid <= 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return terminatePIDWithDescendantsPlatform(ctx, pid)
}

func isElectronSidecarCommand(cmdLine string) bool {
	lower := strings.ToLower(cmdLine)
	return strings.Contains(lower, "sidecar_sdk") || strings.Contains(lower, "register_loader.js")
}

func isAntigravityElectronBinary(info ProcessInfo) bool {
	name := strings.ToLower(strings.TrimSpace(info.ExeName))
	if name == "antigravity.exe" || name == "antigravity" {
		return true
	}
	p := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(info.ExePath), `\`, "/"))
	return strings.Contains(p, ".app/contents/macos/antigravity")
}

func isEligibleDescendantForKill(info ProcessInfo, selfPID int, rootStartNano int64) bool {
	if info.PID <= 0 || info.PID == selfPID {
		return false
	}
	if rootStartNano > 0 && info.StartNano > 0 && info.StartNano < rootStartNano {
		return false
	}
	if isAntigravityElectronBinary(info) && !isElectronSidecarCommand(info.CommandLine) {
		return false
	}
	return true
}

func collectEligibleDescendants(rootPID int, all []ProcessInfo, selfPID int, rootStartNano int64) []int {
	if rootPID <= 0 || len(all) == 0 {
		return nil
	}
	childrenByParent := make(map[int][]ProcessInfo, len(all))
	for _, p := range all {
		if p.ParentPID > 0 {
			childrenByParent[p.ParentPID] = append(childrenByParent[p.ParentPID], p)
		}
	}

	visited := map[int]struct{}{rootPID: {}}
	queue := []int{rootPID}
	var eligible []ProcessInfo

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range childrenByParent[cur] {
			if _, seen := visited[child.PID]; seen {
				continue
			}
			visited[child.PID] = struct{}{}
			if isEligibleDescendantForKill(child, selfPID, rootStartNano) {
				eligible = append(eligible, child)
				queue = append(queue, child.PID)
			}
		}
	}

	out := make([]int, 0, len(eligible))
	for i := len(eligible) - 1; i >= 0; i-- {
		out = append(out, eligible[i].PID)
	}
	return out
}

// TerminateByName forcefully terminates all processes matching the given executable name.
func TerminateByName(ctx context.Context, name string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	return terminateByNamePlatform(ctx, name)
}

// ReadAppVersion reads the file version string of an application binary.
func ReadAppVersion(appPath string) (string, error) {
	appPath = strings.TrimSpace(appPath)
	if appPath == "" {
		return "", errors.New("empty application path")
	}
	return readAppVersionPlatform(appPath)
}

// ConfigureHiddenCommand configures cmd to run without creating a visible console window.
func ConfigureHiddenCommand(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	configureHiddenCommandPlatform(cmd)
}

// StartInProcessTree starts cmd inside an OS-managed process tree (Job Object on Windows).
func StartInProcessTree(cmd *exec.Cmd) (*ProcessTree, error) {
	if cmd == nil {
		return nil, errors.New("nil command")
	}
	return startInProcessTreePlatform(cmd)
}

// Terminate shuts down the process tree and releases OS handles.
func (t *ProcessTree) Terminate(ctx context.Context) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	pid := t.pid
	platform := t.platform
	t.platform = processTreePlatform{}
	t.mu.Unlock()
	return terminateProcessTreePlatform(ctx, pid, platform)
}

// Close terminates the process tree with a short default timeout.
func (t *ProcessTree) Close() error {
	if t == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return t.Terminate(ctx)
}
