package manager

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var timelineLogMu sync.Mutex

// LogSwitchEvent appends a JSON-lines switch event record to the daily switch timeline log.
func LogSwitchEvent(dir, eventType, message string, details map[string]any) {
	targetDir := strings.TrimSpace(dir)
	if targetDir == "" {
		targetDir = "logs"
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return
	}
	filename := fmt.Sprintf("switch_timeline_%s.jsonl", time.Now().Format("2006-01-02"))
	fullPath := filepath.Join(targetDir, filename)

	entry := map[string]any{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"event":     eventType,
		"message":   message,
	}
	if len(details) > 0 {
		entry["details"] = details
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}
	line = append(line, '\n')

	timelineLogMu.Lock()
	defer timelineLogMu.Unlock()

	f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(line)
}

// PruneDailySwitchTimelineLogs removes old switch_timeline_*.jsonl files in dir beyond keepDays.
func PruneDailySwitchTimelineLogs(dir string, keepDays int) {
	if strings.TrimSpace(dir) == "" || keepDays <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "switch_timeline_") && strings.HasSuffix(name, ".jsonl") {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	if len(files) <= keepDays {
		return
	}
	for _, name := range files[:len(files)-keepDays] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}
