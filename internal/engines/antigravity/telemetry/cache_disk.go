package telemetry

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/model"
)

// GetTodayQuotaLogPath returns the daily quota log path for today under baseDir (e.g. logs/quota_log_YYYY-MM-DD.json).
func GetTodayQuotaLogPath(baseDir string) string {
	dir := strings.TrimSpace(baseDir)
	if dir == "" {
		dir = "logs"
	}
	return filepath.Join(dir, fmt.Sprintf("quota_log_%s.json", time.Now().Format("2006-01-02")))
}

// PruneDailyQuotaLogs removes older daily quota_log_*.json files in dir beyond keepDays.
func PruneDailyQuotaLogs(dir string, keepDays int) {
	if strings.TrimSpace(dir) == "" || keepDays <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var logs []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "quota_log_") && strings.HasSuffix(name, ".json") {
			logs = append(logs, name)
		}
	}
	sort.Strings(logs)
	if len(logs) <= keepDays {
		return
	}
	for _, name := range logs[:len(logs)-keepDays] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func normalizeLoadedQuotaEntry(email string, entry *AccountQuotaData) *AccountQuotaData {
	if entry == nil {
		return nil
	}
	if strings.TrimSpace(entry.Email) == "" {
		entry.Email = email
	}
	entry.Email = strings.ToLower(strings.TrimSpace(entry.Email))
	if entry.Tier != "" {
		entry.Tier = NormalizeTier(entry.Tier)
	}
	entry.ProjectID = model.SanitizeCloudCodeProjectID(entry.ProjectID)
	entry.ExtensionBuckets = sanitizeExtensionBuckets(entry.ExtensionBuckets)
	return entry
}

// SaveToDisk atomically writes the cache snapshot to filePath.
func (c *QuotaCache) SaveToDisk() error {
	if c == nil {
		return nil
	}
	// Serialize snapshot creation too, so an earlier poll cannot rename over a newer one.
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.mu.RLock()
	target := strings.TrimSpace(c.filePath)
	snap := QuotaCacheSnapshot{
		SavedAt:      time.Now().UTC(),
		AccountCount: len(c.matrix),
		Matrix:       make(map[string]*AccountQuotaData, len(c.matrix)),
	}
	for k, v := range c.matrix {
		snap.Matrix[k] = cloneAccountQuotaData(v)
	}
	c.mu.RUnlock()

	if target == "" {
		return nil
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".quota_cache_tmp_*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(&snap); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	success = true
	return nil
}

func (c *QuotaCache) loadFile(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var snap QuotaCacheSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.matrix == nil {
		c.matrix = make(map[string]*AccountQuotaData)
	}
	for k, v := range snap.Matrix {
		norm := normalizeLoadedQuotaEntry(k, v)
		if norm != nil && norm.Email != "" {
			c.matrix[norm.Email] = norm
		}
	}
	return nil
}

func (c *QuotaCache) loadFromDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var logs []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "quota_log_") && strings.HasSuffix(name, ".json") {
			logs = append(logs, filepath.Join(dir, name))
		}
	}
	sort.Slice(logs, func(i, j int) bool {
		return logs[i] > logs[j]
	})
	for _, p := range logs {
		if err := c.loadFile(p); err == nil {
			return nil
		}
	}
	return os.ErrNotExist
}

// LoadFromDisk loads the quota cache snapshot from filePath, falling back to the newest daily log in its directory.
func (c *QuotaCache) LoadFromDisk() error {
	if c == nil {
		return nil
	}
	target := c.FilePath()
	if target == "" {
		return nil
	}
	if err := c.loadFile(target); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return c.loadFromDir(filepath.Dir(target))
}
