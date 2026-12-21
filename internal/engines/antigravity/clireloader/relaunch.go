package clireloader

import (
	"context"
	"os"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/continuation"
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

const defaultCLIContinuationPrompt = "Continue if you still have unfinished work in progress. If all tasks are already completed, reply with: Currently there is no work to do."

// Relaunch restores the terminals without dispatching work (including after a failed switch).
func (r *Reloader) Relaunch(ctx context.Context, instances []CLIInstance) (int, error) {
	return r.launchInstances(ctx, instances, "")
}

// ResumeSnapshot matches active conversations to captured terminals by ID.
// Unmatched terminals reopen without receiving a new prompt.
func (r *Reloader) ResumeSnapshot(ctx context.Context, instances []CLIInstance, threads []continuation.ActiveThread, prompt string) *continuation.ContinuationSummary {
	byID := make(map[string]int, len(instances))
	for i, inst := range instances {
		id := strings.ToLower(strings.TrimSpace(inst.ConversationID))
		if _, ok := byID[id]; id != "" && !ok {
			byID[id] = i
		}
	}
	used := make([]bool, len(instances))
	seen := make(map[string]bool, len(threads))
	sum := &continuation.ContinuationSummary{}
	for _, thread := range threads {
		id := strings.ToLower(strings.TrimSpace(thread.ThreadID))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		var inst CLIInstance
		if i, ok := byID[id]; ok {
			inst = instances[i]
			used[i] = true
		} else {
			// Snapshot-only conversations have no known shell or working directory.
			inst.ConversationID = strings.TrimSpace(thread.ThreadID)
			inst.TerminalKind = TerminalWindowsTerminal
			inst.WorkingDir, _ = os.UserHomeDir()
		}
		sum.TotalThreads++
		if _, err := r.RelaunchAndContinue(ctx, []CLIInstance{inst}, prompt); err != nil {
			sum.FailedCount++
			sum.Errors = append(sum.Errors, err.Error())
		} else {
			sum.SuccessCount++
			sum.SuccessThreads = append(sum.SuccessThreads, inst.ConversationID)
		}
	}
	var passive []CLIInstance
	for i, inst := range instances {
		if !used[i] {
			passive = append(passive, inst)
		}
	}
	if _, err := r.Relaunch(ctx, passive); err != nil {
		sum.Errors = append(sum.Errors, err.Error())
	}
	return sum
}

// RelaunchAndContinue relaunches previously captured CLI instances with --conversation and -i flags.
func (r *Reloader) RelaunchAndContinue(ctx context.Context, instances []CLIInstance, prompt string) (int, error) {
	trimmedPrompt := strings.TrimSpace(prompt)
	if trimmedPrompt == "" {
		trimmedPrompt = defaultCLIContinuationPrompt
	}
	return r.launchInstances(ctx, instances, trimmedPrompt)
}

func (r *Reloader) launchInstances(ctx context.Context, instances []CLIInstance, prompt string) (int, error) {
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
		if prompt != "" {
			args = append(args, "-i", prompt)
		}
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
