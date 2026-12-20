package continuation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// GetDefaultHistoryDir returns the default directory for continuation snapshots.
func GetDefaultHistoryDir() string {
	return filepath.Join("logs", "continuation_history")
}

// CaptureSnapshot scans continuation targets and persists an ActiveThreadsSnapshot JSON file to OutputDir.
func CaptureSnapshot(req CaptureRequest) (string, []ActiveThread, error) {
	threads, err := ScanContinuationTargets(req)
	if err != nil {
		return "", nil, err
	}
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		outDir = GetDefaultHistoryDir()
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return "", threads, fmt.Errorf("failed creating snapshot dir: %w", err)
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	snap := ActiveThreadsSnapshot{
		Timestamp:     now.UTC().Format(time.RFC3339),
		ActiveThreads: threads,
	}
	filename := fmt.Sprintf("snapshot_%s.json", now.Format("2006-01-02-15-04-05"))
	fullPath := filepath.Join(outDir, filename)
	payload, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", threads, err
	}
	if err := os.WriteFile(fullPath, payload, 0o600); err != nil {
		return "", threads, err
	}
	return fullPath, threads, nil
}

// ReadSnapshot reads and decodes an ActiveThreadsSnapshot JSON file.
func ReadSnapshot(path string) (*ActiveThreadsSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed reading snapshot file: %w", err)
	}
	var snap ActiveThreadsSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// PruneHistory removes old snapshot_*.json files in dir beyond maxKeep.
func PruneHistory(dir string, maxKeep int) {
	if strings.TrimSpace(dir) == "" || maxKeep <= 0 {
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
		if strings.HasPrefix(name, "snapshot_") && strings.HasSuffix(name, ".json") {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	if len(files) <= maxKeep {
		return
	}
	for _, name := range files[:len(files)-maxKeep] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}
