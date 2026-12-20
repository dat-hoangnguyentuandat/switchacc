package telemetry

import (
	"strings"
	"sync"
)

type QuotaCache struct {
	mu        sync.RWMutex
	matrix    map[string]*CodexQuotaData
	diskMu    sync.Mutex
	dir       string
	epochs    map[string]uint64
	resetBusy map[string]uint64
}

func NewQuotaCache() *QuotaCache {
	return &QuotaCache{
		matrix:    make(map[string]*CodexQuotaData),
		epochs:    make(map[string]uint64),
		resetBusy: make(map[string]uint64),
	}
}

func normalizeCacheKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (c *QuotaCache) Get(email string) (*CodexQuotaData, bool) {
	key := normalizeCacheKey(email)
	if key == "" {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	d, ok := c.matrix[key]
	if !ok || d == nil {
		return nil, false
	}
	return d.Clone(), true
}

func (c *QuotaCache) Set(email string, data *CodexQuotaData) {
	key := normalizeCacheKey(email)
	if key == "" || data == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.matrix == nil {
		c.matrix = make(map[string]*CodexQuotaData)
	}
	cp := data.Clone()
	cp.Email = key
	c.matrix[key] = cp
}

func (c *QuotaCache) Delete(email string) {
	key := normalizeCacheKey(email)
	if key == "" {
		return
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.matrix, key)
	if c.epochs != nil {
		c.epochs[key]++
	}
	delete(c.resetBusy, key)
}

func (c *QuotaCache) ReadEpoch(email string) uint64 {
	key := normalizeCacheKey(email)
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.epochs[key]
}

func (c *QuotaCache) CurrentEpoch(email string) uint64 {
	key := normalizeCacheKey(email)
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.epochs[key]
}

func (c *QuotaCache) IsResetBusy(email string) bool {
	key := normalizeCacheKey(email)
	if key == "" {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, busy := c.resetBusy[key]
	return busy
}

func (c *QuotaCache) ReserveReset(email string) (uint64, bool) {
	key := normalizeCacheKey(email)
	if key == "" {
		return 0, false
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resetBusy == nil {
		c.resetBusy = make(map[string]uint64)
	}
	if c.epochs == nil {
		c.epochs = make(map[string]uint64)
	}
	if _, busy := c.resetBusy[key]; busy {
		return 0, false
	}
	c.epochs[key]++
	ep := c.epochs[key]
	c.resetBusy[key] = ep
	return ep, true
}

func (c *QuotaCache) ReleaseReset(email string, epoch uint64) {
	key := normalizeCacheKey(email)
	if key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur, ok := c.resetBusy[key]; ok && (epoch == 0 || cur == epoch) {
		delete(c.resetBusy, key)
	}
}

func (c *QuotaCache) CommitRead(email string, epoch uint64, data *CodexQuotaData) bool {
	key := normalizeCacheKey(email)
	if key == "" || data == nil {
		return false
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.matrix == nil {
		c.matrix = make(map[string]*CodexQuotaData)
	}
	if c.epochs == nil {
		c.epochs = make(map[string]uint64)
	}
	if curEpoch := c.epochs[key]; epoch < curEpoch {
		return false
	}
	if existing, ok := c.matrix[key]; ok && existing != nil {
		if existing.FetchedAt.After(data.FetchedAt) && data.Epoch <= existing.Epoch {
			return false
		}
		if data.ResetCredits == nil && existing.ResetCredits != nil &&
			existing.AccountID == data.AccountID && existing.Generation == data.Generation {
			data.ResetCredits = existing.ResetCredits.Clone()
		}
	}
	cp := data.Clone()
	cp.Email = key
	cp.Epoch = epoch
	c.matrix[key] = cp
	return true
}

func (c *QuotaCache) MergeResetCredits(email string, epoch uint64, credits *ResetCreditsData) bool {
	key := normalizeCacheKey(email)
	if key == "" || credits == nil {
		return false
	}
	c.diskMu.Lock()
	defer c.diskMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.matrix == nil {
		c.matrix = make(map[string]*CodexQuotaData)
	}
	if curEpoch := c.epochs[key]; epoch < curEpoch {
		return false
	}
	existing, ok := c.matrix[key]
	if !ok || existing == nil {
		c.matrix[key] = &CodexQuotaData{
			Email:        key,
			Source:       SourceWhamUsageCurrent,
			AccountID:    credits.AccountID,
			Generation:   credits.Generation,
			ResetCredits: credits.Clone(),
			ErrorCode:    "no_data",
		}
		return true
	}
	if existing.ResetCredits != nil && existing.ResetCredits.FetchedAt.After(credits.FetchedAt) {
		return false
	}
	cp := existing.Clone()
	cp.ResetCredits = credits.Clone()
	c.matrix[key] = cp
	return true
}
