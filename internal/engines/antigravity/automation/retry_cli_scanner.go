package automation

import (
	"context"
	"path/filepath"
	"strings"

	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/platform/paths"
)

func (r *RetryCoordinator) effectiveCLIDataDirLocked() string {
	if strings.TrimSpace(r.cliDataDir) != "" {
		return strings.TrimSpace(r.cliDataDir)
	}
	return paths.AntigravityCLIDataDir()
}

func (r *RetryCoordinator) effectiveCLIDataDir() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.effectiveCLIDataDirLocked()
}

func (r *RetryCoordinator) isCLIRunning() bool {
	if r != nil && r.cliRunningFn != nil {
		return r.cliRunningFn()
	}
	return false
}

func (r *RetryCoordinator) defaultResolveConversationModel(convID string) string {
	dir := r.effectiveCLIDataDir()
	if dir == "" || strings.TrimSpace(convID) == "" {
		return ""
	}
	modelID, _, _ := continuation.ExtractConversationModelMetadata(filepath.Join(dir, "conversations", convID+".db"))
	return modelID
}

func (r *RetryCoordinator) resolveConversationModel(convID string) string {
	if r != nil && r.modelResolverFn != nil {
		if m := strings.TrimSpace(r.modelResolverFn(convID)); m != "" {
			return m
		}
	}
	return r.defaultResolveConversationModel(convID)
}

func (r *RetryCoordinator) pruneSeenCLIStepsLocked(active map[string]int) {
	if len(r.seenCLISteps) == 0 {
		return
	}
	for k := range r.seenCLISteps {
		if _, ok := active[k]; !ok {
			delete(r.seenCLISteps, k)
		}
	}
}

func (r *RetryCoordinator) freezeCLIStepWatermarksLocked() {
	dir := r.effectiveCLIDataDirLocked()
	if dir == "" {
		return
	}
	snap := continuation.SnapshotMaxCLIStepIndices(filepath.Join(dir, "conversations"))
	if r.seenCLISteps == nil {
		r.seenCLISteps = make(map[string]int, len(snap))
	}
	for k, v := range snap {
		if v > r.seenCLISteps[k] {
			r.seenCLISteps[k] = v
		}
	}
}

func (r *RetryCoordinator) scanCLIQuotaFailures(ctx context.Context) {
	if !r.isCLIRunning() {
		return
	}
	dir := r.effectiveCLIDataDir()
	if dir == "" {
		return
	}
	convDir := filepath.Join(dir, "conversations")
	sumPath := filepath.Join(dir, "conversation_summaries.db")

	r.mu.Lock()
	baseline := make(map[string]int, len(r.seenCLISteps))
	for k, v := range r.seenCLISteps {
		baseline[k] = v
	}
	r.mu.Unlock()

	failures, err := continuation.InspectCLIQuotaFailures(convDir, sumPath, baseline)
	if err != nil || len(failures) == 0 {
		return
	}

	r.mu.Lock()
	if r.seenCLISteps == nil {
		r.seenCLISteps = make(map[string]int)
	}
	for _, f := range failures {
		if f.StepIdx > r.seenCLISteps[f.ThreadID] {
			r.seenCLISteps[f.ThreadID] = f.StepIdx
		}
	}
	r.mu.Unlock()

	for _, f := range failures {
		if f.IsTOSViolation && r.onTosDetected != nil {
			r.onTosDetected(f.ThreadID, f.ErrorText)
		}
		if r.modelCacheFn != nil && strings.TrimSpace(f.Model) != "" {
			r.modelCacheFn(f.Model, f.ModelSlug, f.ModelLabel)
		}
		r.invokeSwitch(ctx, f.ThreadID, f.Model, f.ErrorText)
		break
	}
}
