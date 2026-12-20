package automation

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/platform/paths"
)

func (c *AutomationController) effectiveCLIDataDir() string {
	if c != nil {
		c.mu.Lock()
		dir := strings.TrimSpace(c.cliDataDir)
		c.mu.Unlock()
		if dir != "" {
			return dir
		}
	}
	return paths.AntigravityCLIDataDir()
}

func (c *AutomationController) defaultScanActiveThreads(ctx context.Context) ([]reloader.ActiveThread, error) {
	_ = ctx
	threads, err := reloader.ScanActiveConversations("", "", 2*time.Hour)
	if err != nil {
		return nil, err
	}
	if cliDir := c.effectiveCLIDataDir(); cliDir != "" {
		cliThreads, cerr := reloader.ScanActiveConversations(
			filepath.Join(cliDir, "conversations"),
			filepath.Join(cliDir, "conversation_summaries.db"),
			2*time.Hour,
		)
		if cerr == nil && len(cliThreads) > 0 {
			seen := make(map[string]struct{}, len(threads))
			for _, t := range threads {
				seen[t.ThreadID] = struct{}{}
			}
			for _, ct := range cliThreads {
				if _, dup := seen[ct.ThreadID]; !dup {
					threads = append(threads, ct)
				}
			}
		}
	}
	return threads, nil
}

func (c *AutomationController) scanActiveThreads(ctx context.Context) ([]reloader.ActiveThread, error) {
	if c != nil && c.activeThreadsFn != nil {
		return c.activeThreadsFn(ctx)
	}
	return c.defaultScanActiveThreads(ctx)
}
