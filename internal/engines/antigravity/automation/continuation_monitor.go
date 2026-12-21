package automation

import (
	"path/filepath"
	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/engines/antigravity/manager"
	"switchacc/internal/platform/paths"
	"time"
)

// Observe persisted CLI steps without sending another prompt. A new step proves
// conversation activity, but does not imply that the user's task has completed.
func (c *AutomationController) observeCLIContinuation(res *manager.SwitchResult, baseline map[string]int) {
	if res == nil || res.ContinuationSummary == nil {
		return
	}
	pending := make(map[string]int)
	for _, id := range res.ContinuationSummary.SuccessThreads {
		if n, ok := baseline[id]; ok {
			pending[id] = n
		}
	}
	if len(pending) == 0 {
		return
	}
	ctx := c.monitorContext()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		timeout := time.NewTimer(30 * time.Second)
		defer timeout.Stop()
		dir := filepath.Join(paths.AntigravityCLIDataDir(), "conversations")
		for {
			select {
			case <-ctx.Done():
				return
			case <-timeout.C:
				c.EmitStatus(StatusError, "CLI reopened, but new conversation activity has not been confirmed", pending)
				return
			case <-ticker.C:
				if !c.enabled.Load() {
					return
				}
				current := continuation.SnapshotMaxCLIStepIndices(dir)
				for id, n := range pending {
					if current[id] > n {
						c.EmitStatus(StatusCode("cli_activity_confirmed"), "New CLI conversation activity detected", id)
						delete(pending, id)
					}
				}
				if len(pending) == 0 {
					return
				}
			}
		}
	}()
}
