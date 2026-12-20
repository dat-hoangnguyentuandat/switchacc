package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// DiscoveredAccountEnvelope represents an email discovered from local Chrome profiles.
type DiscoveredAccountEnvelope struct {
	Email     string  `json:"email"`
	ScannedAt float64 `json:"scanned_at"`
	Added     bool    `json:"added,omitempty"`
}

// DiscoveredStore persists discovered candidate account emails on disk.
type DiscoveredStore struct {
	dir string
	mu  sync.RWMutex
}

// NewDiscoveredStore creates a DiscoveredStore rooted at dir.
func NewDiscoveredStore(dir string) (*DiscoveredStore, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, fmt.Errorf("discovered store directory is empty")
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, err
	}
	return &DiscoveredStore{dir: absDir}, nil
}

// SaveDiscovered writes or updates a discovered account record.
func (d *DiscoveredStore) SaveDiscovered(email string, added bool) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return fmt.Errorf("email cannot be empty")
	}
	targetPath, err := SafeAccountPath(d.dir, email)
	if err != nil {
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	env := DiscoveredAccountEnvelope{
		Email:     email,
		ScannedAt: float64(time.Now().UnixNano()) / 1e9,
		Added:     added,
	}
	return writeDiscoveredAtomically(d.dir, targetPath, &env)
}

// RecordMissing saves a discovered email only if no record already exists for it.
func (d *DiscoveredStore) RecordMissing(email string) (bool, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return false, nil
	}
	targetPath, err := SafeAccountPath(d.dir, email)
	if err != nil {
		return false, err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if _, serr := os.Stat(targetPath); serr == nil {
		return false, nil
	}
	env := DiscoveredAccountEnvelope{
		Email:     email,
		ScannedAt: float64(time.Now().UnixNano()) / 1e9,
		Added:     false,
	}
	if err := writeDiscoveredAtomically(d.dir, targetPath, &env); err != nil {
		return false, err
	}
	return true, nil
}

// SetDiscoveredAdded updates the Added flag for an existing discovered account record.
func (d *DiscoveredStore) SetDiscoveredAdded(email string, added bool) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return nil
	}
	targetPath, err := SafeAccountPath(d.dir, email)
	if err != nil {
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	var env DiscoveredAccountEnvelope
	if raw, rerr := os.ReadFile(targetPath); rerr == nil {
		_ = json.Unmarshal(raw, &env)
	} else if !errors.Is(rerr, os.ErrNotExist) {
		return rerr
	}
	env.Email = email
	if env.ScannedAt == 0 {
		env.ScannedAt = float64(time.Now().UnixNano()) / 1e9
	}
	env.Added = added
	return writeDiscoveredAtomically(d.dir, targetPath, &env)
}

// HasDiscovered reports whether a discovered record exists for email.
func (d *DiscoveredStore) HasDiscovered(email string) bool {
	targetPath, err := SafeAccountPath(d.dir, email)
	if err != nil {
		return false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	info, err := os.Stat(targetPath)
	return err == nil && !info.IsDir()
}

// DeleteDiscovered removes the discovered record for email.
func (d *DiscoveredStore) DeleteDiscovered(email string) error {
	targetPath, err := SafeAccountPath(d.dir, email)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := os.Remove(targetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ListDiscoveredRecords returns all discovered account records sorted by email.
func (d *DiscoveredStore) ListDiscoveredRecords() ([]DiscoveredAccountEnvelope, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	entries, err := os.ReadDir(d.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	records := make([]DiscoveredAccountEnvelope, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".json") || strings.HasPrefix(lower, ".discovered-") {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(d.dir, name))
		if rerr != nil {
			continue
		}
		var env DiscoveredAccountEnvelope
		if uerr := json.Unmarshal(raw, &env); uerr != nil {
			continue
		}
		env.Email = strings.TrimSpace(strings.ToLower(env.Email))
		if env.Email == "" {
			continue
		}
		records = append(records, env)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Email < records[j].Email
	})
	return records, nil
}

func writeDiscoveredAtomically(dir, targetPath string, env *DiscoveredAccountEnvelope) error {
	tmp, err := os.CreateTemp(dir, ".discovered-*.tmp")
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
	if err := enc.Encode(env); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	success = true
	return nil
}
