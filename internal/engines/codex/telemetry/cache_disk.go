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

	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
)

const (
	quotaLogSuffix  = "_codex_quota_log.json"
	quotaDateLayout = "2006-01-02"
	quotaSchemaVer  = 1
)

type quotaSnapshot struct {
	Version int                        `json:"schema_version"`
	SavedAt time.Time                  `json:"saved_at"`
	Count   int                        `json:"account_count"`
	Matrix  map[string]*CodexQuotaData `json:"matrix"`
}

func NewQuotaCacheWithDir(dir string) (*QuotaCache, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("empty quota directory")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	c := NewQuotaCache()
	c.dir = abs
	return c, nil
}

func quotaDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("unsafe quota directory")
	}
	return nil
}

func quotaDay(filename string, loc *time.Location) (time.Time, bool) {
	if !strings.HasSuffix(filename, quotaLogSuffix) {
		return time.Time{}, false
	}
	prefix := strings.TrimSuffix(filename, quotaLogSuffix)
	if loc == nil {
		loc = time.Local
	}
	t, err := time.ParseInLocation(quotaDateLayout, prefix, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func quotaToday(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

func (c *QuotaCache) SaveToDisk() error {
	if strings.TrimSpace(c.dir) == "" {
		return errors.New("quota disk cache not configured")
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()

	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	if err := quotaDirectory(c.dir); err != nil {
		return err
	}

	c.mu.RLock()
	mat := make(map[string]*CodexQuotaData, len(c.matrix))
	for k, v := range c.matrix {
		if v != nil {
			mat[k] = v.Clone()
		}
	}
	c.mu.RUnlock()

	now := time.Now()
	snap := quotaSnapshot{
		Version: quotaSchemaVer,
		SavedAt: now.UTC(),
		Count:   len(mat),
		Matrix:  mat,
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}

	dst := filepath.Join(c.dir, now.Format(quotaDateLayout)+quotaLogSuffix)
	if info, err := os.Lstat(dst); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("unsafe quota file")
		}
	}

	tmp, err := os.CreateTemp(c.dir, ".quota-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceQuotaFile(tmpName, dst)
}

func (c *QuotaCache) PruneDailyLogs(keepDays int) error {
	if strings.TrimSpace(c.dir) == "" {
		return errors.New("quota disk cache not configured")
	}
	if keepDays <= 0 {
		keepDays = 7
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()

	if _, err := os.Stat(c.dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := quotaDirectory(c.dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	cutoff := quotaToday(time.Now()).AddDate(0, 0, -keepDays)
	for _, entry := range entries {
		day, ok := quotaDay(entry.Name(), time.Local)
		if !ok || !day.Before(cutoff) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		_ = os.Remove(filepath.Join(c.dir, entry.Name()))
	}
	return nil
}

func validCachedQuota(d *CodexQuotaData, now time.Time) bool {
	if d == nil {
		return false
	}
	if d.Source != "" && d.Source != SourceWhamUsageCurrent {
		return false
	}
	if !d.HasData && !d.IsError {
		return false
	}
	if d.FetchedAt.IsZero() || d.FetchedAt.After(now.Add(5*time.Minute)) {
		return false
	}
	return true
}

func (c *QuotaCache) LoadFromDisk(st store.AccountStore) error {
	if strings.TrimSpace(c.dir) == "" || st == nil {
		return errors.New("quota cache dependencies missing")
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()

	if _, err := os.Stat(c.dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := quotaDirectory(c.dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}

	type datedFile struct {
		name string
		day  time.Time
	}
	now := time.Now()
	today := quotaToday(now)
	oldest := today.AddDate(0, 0, -7)
	var files []datedFile
	for _, entry := range entries {
		day, ok := quotaDay(entry.Name(), now.Location())
		if !ok || day.Before(oldest) || day.After(today.AddDate(0, 0, 1)) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, datedFile{name: entry.Name(), day: day})
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].day.After(files[j].day)
	})

	accounts, err := st.ListAccounts()
	if err != nil {
		return err
	}
	validAccounts := make(map[string]*model.CodexAccountEnvelope, len(accounts))
	for _, acc := range accounts {
		if acc != nil {
			validAccounts[normalizeCacheKey(acc.Email)] = acc
		}
	}

	for _, f := range files {
		full := filepath.Join(c.dir, f.name)
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var snap quotaSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			return fmt.Errorf("invalid quota snapshot %s: %w", f.name, err)
		}
		for k, d := range snap.Matrix {
			email := normalizeCacheKey(k)
			acc, ok := validAccounts[email]
			if !ok || !validCachedQuota(d, now) {
				continue
			}
			if toks, err := acc.GetTokens(); err == nil && toks != nil {
				if d.AccountID != "" && toks.AccountID != "" && d.AccountID != toks.AccountID {
					continue
				}
			}
			gen := acc.Generation
			if gen == "" {
				gen = model.CredentialGeneration(acc.AuthData)
			}
			if d.Generation != "" && gen != "" && d.Generation != gen {
				continue
			}
			if existing, has := c.Get(email); has && existing.FetchedAt.After(d.FetchedAt) {
				continue
			}
			c.Set(email, d)
		}
		break
	}
	return nil
}

func (c *QuotaCache) RemoveMissing(accounts []*model.CodexAccountEnvelope) {
	keep := make(map[string]*model.CodexAccountEnvelope, len(accounts))
	for _, acc := range accounts {
		if acc != nil {
			keep[normalizeCacheKey(acc.Email)] = acc
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for email, d := range c.matrix {
		acc, ok := keep[email]
		if !ok {
			delete(c.matrix, email)
			continue
		}
		if d == nil {
			continue
		}
		if toks, err := acc.GetTokens(); err == nil && toks != nil {
			if d.AccountID != "" && toks.AccountID != "" && d.AccountID != toks.AccountID {
				delete(c.matrix, email)
				continue
			}
		}
		gen := acc.Generation
		if gen == "" {
			gen = model.CredentialGeneration(acc.AuthData)
		}
		if d.Generation != "" && gen != "" && d.Generation != gen {
			delete(c.matrix, email)
		}
	}
}
