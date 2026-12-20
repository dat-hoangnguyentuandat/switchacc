package clireloader

import (
	"context"
	"os"
	"strings"
	"time"
)

func isFileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (r *Reloader) anyInstanceStillLingering(instances []CLIInstance) bool {
	procs, err := r.listProcesses()
	if err != nil {
		return false
	}
	alive := make(map[int]struct{}, len(procs))
	for _, p := range procs {
		alive[p.PID] = struct{}{}
	}
	for _, inst := range instances {
		if _, ok := alive[inst.PID]; ok {
			return true
		}
	}
	return false
}

// StopInstances gracefully terminates all captured CLI instances and waits until they exit.
func (r *Reloader) StopInstances(ctx context.Context, instances []CLIInstance) error {
	for _, inst := range instances {
		if inst.PID <= 0 {
			continue
		}
		_ = r.killProcess(ctx, inst.PID, 5*time.Second)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if !r.anyInstanceStillLingering(instances) {
			return nil
		}
		if err := r.Sleep(ctx, 200*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

const defaultCLIContinuationPrompt = "Please continue where you left off."

// RelaunchAndContinue relaunches previously captured CLI instances with --conversation and -i flags.
func (r *Reloader) RelaunchAndContinue(ctx context.Context, instances []CLIInstance, prompt string) (int, error) {
	if len(instances) == 0 {
		return 0, nil
	}
	trimmedPrompt := strings.TrimSpace(prompt)
	if trimmedPrompt == "" {
		trimmedPrompt = defaultCLIContinuationPrompt
	}
	launched := 0
	var firstErr error
	for _, inst := range instances {
		bin := strings.TrimSpace(inst.BinaryPath)
		if bin == "" || !isFileExists(bin) {
			bin = r.resolveBinaryPath()
		}
		args := append([]string(nil), inst.PreservedFlags...)
		if cid := strings.TrimSpace(inst.ConversationID); cid != "" {
			args = append(args, "--conversation", cid)
		}
		args = append(args, "-i", trimmedPrompt)
		spec := LaunchSpec{
			TerminalKind: inst.TerminalKind,
			BinaryPath:   bin,
			WorkingDir:   inst.WorkingDir,
			Args:         args,
		}
		if err := r.launchTerminal(ctx, spec); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		launched++
		_ = r.Sleep(ctx, 250*time.Millisecond)
	}
	return launched, firstErr
}
