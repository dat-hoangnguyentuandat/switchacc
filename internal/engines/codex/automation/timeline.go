package automation

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/engines/codex/model"
)

func (c *AutomationController) reportReactiveSwitchError(reason string, hints []model.SessionHint, err error) {
	if c == nil || err == nil {
		return
	}
	parts := make([]string, 0, len(hints))
	for _, h := range hints {
		if h.TurnID != "" {
			parts = append(parts, h.ThreadID+"/"+h.TurnID)
		} else if h.ThreadID != "" {
			parts = append(parts, h.ThreadID)
		}
	}
	chatDesc := strings.Join(parts, ", ")
	msg := fmt.Sprintf("%s: %v (thread/turn: %s)", reason, err, chatDesc)

	dir := strings.TrimSpace(c.timelineDir)
	if dir == "" {
		dir = filepath.Join("logs", "switch_timeline")
	}
	now := time.Now()
	if mkErr := os.MkdirAll(dir, 0o700); mkErr == nil {
		logPath := filepath.Join(dir, now.Format("2006-01-02")+"_switch_timeline.log")
		if f, oErr := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); oErr == nil {
			clean := strings.ReplaceAll(strings.ReplaceAll(msg, "\r", " "), "\n", " ")
			_, _ = fmt.Fprintf(f, "[%s] [CODEX_WATCH_ERROR] %s\n", now.Format("15:04:05.000"), clean)
			_ = f.Close()
		} else {
			log.Printf("[Codex] %s; timeline write failed: %v", msg, oErr)
		}
	}

	c.emitStatus(StatusWarning, msg, map[string]any{
		"reason": reason,
		"error":  err.Error(),
		"chats":  hints,
	})
}
