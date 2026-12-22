package telemetry

import (
	"strings"
	"sync"
	"time"
)

// QuotaCacheSnapshot is the JSON envelope persisted on disk by QuotaCache.
type QuotaCacheSnapshot struct {
	SavedAt      time.Time                    `json:"saved_at"`
	AccountCount int                          `json:"account_count"`
	Matrix       map[string]*AccountQuotaData `json:"matrix"`
}

// QuotaCache maintains an in-memory and on-disk cache of AccountQuotaData per email.
type QuotaCache struct {
	filePath string
	saveMu   sync.Mutex
	mu       sync.RWMutex
	matrix   map[string]*AccountQuotaData
}

// NewQuotaCache creates a QuotaCache backed by filePath.
func NewQuotaCache(filePath string) *QuotaCache {
	return &QuotaCache{
		filePath: strings.TrimSpace(filePath),
		matrix:   make(map[string]*AccountQuotaData),
	}
}

// IsSummaryBucketName reports whether name is a generic summary bucket placeholder rather than an extension model.
func IsSummaryBucketName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "", "default", "summary", "all", "total", "unknown", "claude", "gemini", "5h", "weekly":
		return true
	default:
		for _, sep := range []string{"-", ":", " "} {
			for _, family := range []string{"gemini", "claude", "3p"} {
				if n == family+sep+"5h" || n == family+sep+"weekly" {
					return true
				}
			}
		}
		return false
	}
}

func sanitizeExtensionBuckets(in map[string]ModelQuotaBucket) map[string]ModelQuotaBucket {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]ModelQuotaBucket, len(in))
	for k, v := range in {
		if IsSummaryBucketName(k) {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneAccountQuotaData(src *AccountQuotaData) *AccountQuotaData {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.RawBuckets) > 0 {
		cp.RawBuckets = append([]ModelQuotaBucket(nil), src.RawBuckets...)
	}
	if len(src.ExtensionBuckets) > 0 {
		cp.ExtensionBuckets = make(map[string]ModelQuotaBucket, len(src.ExtensionBuckets))
		for k, v := range src.ExtensionBuckets {
			cp.ExtensionBuckets[k] = v
		}
	}
	if len(src.Models) > 0 {
		cp.Models = make([]ModelQuotaItem, len(src.Models))
		for i, m := range src.Models {
			mc := m
			if m.RemainingFraction != nil {
				f := *m.RemainingFraction
				mc.RemainingFraction = &f
			}
			cp.Models[i] = mc
		}
	}
	if len(src.Credits) > 0 {
		cp.Credits = append([]CreditInfo(nil), src.Credits...)
	}
	if src.QuotaError != nil {
		qe := *src.QuotaError
		cp.QuotaError = &qe
	}
	return &cp
}

func isPermanentAuthFailureForCache(data *AccountQuotaData) bool {
	if data == nil {
		return false
	}
	if data.TosBlocked || data.IsForbidden || data.ValidationURL != "" || isOAuthRequiredQuota(data) {
		return true
	}
	if data.Status == QuotaStatusUnauthorized || data.Status == QuotaStatusForbidden || data.Status == QuotaStatusTosBlocked {
		return true
	}
	if data.QuotaError != nil && (data.QuotaError.Code == 401 || data.QuotaError.Code == 403) {
		return true
	}
	return false
}

// PreserveFailedQuotaSummary merges previously cached quota buckets into a failed/stale refresh result.
func PreserveFailedQuotaSummary(prev, next *AccountQuotaData) *AccountQuotaData {
	if next == nil {
		return cloneAccountQuotaData(prev)
	}
	if prev == nil || isPermanentAuthFailureForCache(next) {
		return next
	}
	oldTier, newTier := NormalizeTier(prev.Tier), NormalizeTier(next.Tier)
	if oldTier != "" && oldTier != "--" && newTier != "" && newTier != "--" && oldTier != newTier {
		return next
	}
	if next.ProjectID != "" && prev.ProjectID != "" && next.ProjectID != prev.ProjectID {
		return next
	}
	merged := cloneAccountQuotaData(next)
	if len(merged.RawBuckets) == 0 && len(prev.RawBuckets) > 0 {
		merged.QuotaLevel, merged.ResetTime = prev.QuotaLevel, prev.ResetTime
		if prev.Claude.ModelID != "" {
			merged.Claude = prev.Claude
		}
		if prev.Gemini.ModelID != "" {
			merged.Gemini = prev.Gemini
		}
		merged.RawBuckets = append([]ModelQuotaBucket(nil), prev.RawBuckets...)
	}
	if merged.Claude.ModelID == "" && prev.Claude.ModelID != "" {
		merged.Claude = prev.Claude
	}
	if merged.Gemini.ModelID == "" && prev.Gemini.ModelID != "" {
		merged.Gemini = prev.Gemini
	}
	if len(merged.Models) == 0 && len(prev.Models) > 0 {
		merged.Models = cloneAccountQuotaData(&AccountQuotaData{Models: prev.Models}).Models
	}
	if len(merged.ExtensionBuckets) == 0 && len(prev.ExtensionBuckets) > 0 {
		merged.ExtensionBuckets = sanitizeExtensionBuckets(prev.ExtensionBuckets)
	}
	if merged.Tier == "" && prev.Tier != "" {
		merged.Tier = prev.Tier
	}
	if merged.ProjectID == "" && prev.ProjectID != "" {
		merged.ProjectID = prev.ProjectID
	}
	return merged
}

// FilePath returns the cache snapshot file path.
func (c *QuotaCache) FilePath() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.filePath
}

// Get returns a defensive clone of the cached AccountQuotaData for email.
func (c *QuotaCache) Get(email string) (*AccountQuotaData, bool) {
	if c == nil {
		return nil, false
	}
	key := strings.ToLower(strings.TrimSpace(email))
	c.mu.RLock()
	defer c.mu.RUnlock()
	v, ok := c.matrix[key]
	if !ok || v == nil {
		return nil, false
	}
	return cloneAccountQuotaData(v), true
}

// Update stores a defensive clone of data in the cache.
func (c *QuotaCache) Update(data *AccountQuotaData) {
	c.update(data)
}

// update returns the snapshot from this poll, even if another poll completes immediately.
func (c *QuotaCache) update(data *AccountQuotaData) *AccountQuotaData {
	if c == nil || data == nil {
		return data
	}
	key := strings.ToLower(strings.TrimSpace(data.Email))
	if key == "" {
		return data
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.matrix == nil {
		c.matrix = make(map[string]*AccountQuotaData)
	}
	if data.QuotaSummaryStale || data.Status == QuotaStatusError || data.Status == QuotaStatusDisabled {
		data = PreserveFailedQuotaSummary(c.matrix[key], data)
	}
	c.matrix[key] = cloneAccountQuotaData(data)
	return data
}

// Delete removes email from the cache.
func (c *QuotaCache) Delete(email string) {
	if c == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(email))
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.matrix, key)
}

// GetAll returns defensive clones of all cached AccountQuotaData entries.
func (c *QuotaCache) GetAll() map[string]*AccountQuotaData {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]*AccountQuotaData, len(c.matrix))
	for k, v := range c.matrix {
		out[k] = cloneAccountQuotaData(v)
	}
	return out
}
