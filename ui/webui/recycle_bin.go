package webui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchacc/internal/core/storage"
	agmodel "switchacc/internal/engines/antigravity/model"
	cxmodel "switchacc/internal/engines/codex/model"
)

type RecycledAccount struct {
	ID        string          `json:"id"`
	Platform  string          `json:"platform"`
	Email     string          `json:"email"`
	DeletedAt string          `json:"deletedAt"`
	Payload   json.RawMessage `json:"payload"`
}

type WakeupConfig struct {
	Enabled         bool   `json:"enabled"`
	IntervalMinutes int    `json:"intervalMinutes"`
	LastRunAt       string `json:"lastRunAt"`
}

type extraStore struct {
	mu          sync.RWMutex
	binPath     string
	wakeupPath  string
	bin         []RecycledAccount
	wakeup      map[string]WakeupConfig
}

func newExtraStore() *extraStore {
	logsDir := storage.ResolveLogsDir()
	s := &extraStore{
		binPath:    filepath.Join(logsDir, "recycle_bin.json"),
		wakeupPath: filepath.Join(logsDir, "wakeup_tasks.json"),
		wakeup: map[string]WakeupConfig{
			"antigravity": {Enabled: true, IntervalMinutes: 5},
			"codex":       {Enabled: false, IntervalMinutes: 10},
		},
	}
	s.load()
	return s
}

func (s *extraStore) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if raw, err := os.ReadFile(s.binPath); err == nil {
		_ = json.Unmarshal(raw, &s.bin)
	}
	if raw, err := os.ReadFile(s.wakeupPath); err == nil {
		var m map[string]WakeupConfig
		if json.Unmarshal(raw, &m) == nil && len(m) > 0 {
			for k, v := range m {
				s.wakeup[k] = v
			}
		}
	}
}

func (s *extraStore) saveBinLocked() {
	_ = os.MkdirAll(filepath.Dir(s.binPath), 0o755)
	if raw, err := json.MarshalIndent(s.bin, "", "  "); err == nil {
		_ = os.WriteFile(s.binPath, raw, 0o600)
	}
}

func (s *extraStore) saveWakeupLocked() {
	_ = os.MkdirAll(filepath.Dir(s.wakeupPath), 0o755)
	if raw, err := json.MarshalIndent(s.wakeup, "", "  "); err == nil {
		_ = os.WriteFile(s.wakeupPath, raw, 0o600)
	}
}

func (s *extraStore) Push(platform, email string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := RecycledAccount{
		ID:        platform + ":" + strings.ToLower(strings.TrimSpace(email)) + ":" + time.Now().Format("20060102150405"),
		Platform:  platform,
		Email:     email,
		DeletedAt: time.Now().Local().Format("02/01/2006 15:04:05"),
		Payload:   raw,
	}
	s.bin = append([]RecycledAccount{rec}, s.bin...)
	if len(s.bin) > 50 {
		s.bin = s.bin[:50]
	}
	s.saveBinLocked()
}

func (s *extraStore) ListBin(platform string) []RecycledAccount {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]RecycledAccount, 0)
	for _, r := range s.bin {
		if platform == "" || strings.EqualFold(r.Platform, platform) {
			out = append(out, r)
		}
	}
	return out
}

func (s *extraStore) Take(id string) (RecycledAccount, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.bin {
		if r.ID == id {
			s.bin = append(s.bin[:i], s.bin[i+1:]...)
			s.saveBinLocked()
			return r, true
		}
	}
	return RecycledAccount{}, false
}

func (s *extraStore) Empty(platform string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if platform == "" {
		s.bin = nil
	} else {
		kept := make([]RecycledAccount, 0)
		for _, r := range s.bin {
			if !strings.EqualFold(r.Platform, platform) {
				kept = append(kept, r)
			}
		}
		s.bin = kept
	}
	s.saveBinLocked()
}

func (s *extraStore) GetWakeup(platform string) WakeupConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if cfg, ok := s.wakeup[platform]; ok {
		return cfg
	}
	return WakeupConfig{Enabled: false, IntervalMinutes: 10}
}

func (s *extraStore) SetWakeup(platform string, cfg WakeupConfig) WakeupConfig {
	if cfg.IntervalMinutes < 1 {
		cfg.IntervalMinutes = 5
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.wakeup[platform]
	if cfg.LastRunAt == "" {
		cfg.LastRunAt = prev.LastRunAt
	}
	s.wakeup[platform] = cfg
	s.saveWakeupLocked()
	return cfg
}

func (s *extraStore) MarkWakeupRun(platform string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.wakeup[platform]
	cfg.LastRunAt = time.Now().Local().Format("02/01/2006 15:04:05")
	s.wakeup[platform] = cfg
	s.saveWakeupLocked()
}

// --- HTTP Handlers ---

func (b *Backend) handleRecycleBinList(w http.ResponseWriter, r *http.Request) {
	platform := r.URL.Query().Get("platform")
	writeJSON(w, map[string]any{"ok": true, "items": b.extra.ListBin(platform)})
}

func (b *Backend) handleRecycleBinRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rec, ok := b.extra.Take(req.ID)
	if !ok {
		http.Error(w, "Không tìm thấy mục trong thùng rác", http.StatusNotFound)
		return
	}
	switch strings.ToLower(rec.Platform) {
	case "antigravity":
		if b.agMgr != nil {
			var tok agmodel.TokenData
			if err := json.Unmarshal(rec.Payload, &tok); err == nil {
				_ = b.agMgr.Store().SaveAccount(rec.Email, &tok)
				if b.agPool != nil {
					go func() { _, _ = b.agPool.PollAccount(b.ctx, rec.Email) }()
				}
			}
		}
	case "codex":
		if b.cxStore != nil {
			var env cxmodel.CodexAccountEnvelope
			if err := json.Unmarshal(rec.Payload, &env); err == nil {
				_ = b.cxStore.SaveAccount(rec.Email, &env)
			}
		}
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đã khôi phục tài khoản " + rec.Email})
}

func (b *Backend) handleRecycleBinPurge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string `json:"id"`
		Platform string `json:"platform"`
		EmptyAll bool   `json:"emptyAll"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.EmptyAll {
		b.extra.Empty(req.Platform)
	} else if req.ID != "" {
		_, _ = b.extra.Take(req.ID)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleWakeup(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		platform := r.URL.Query().Get("platform")
		writeJSON(w, map[string]any{"ok": true, "config": b.extra.GetWakeup(platform)})
		return
	}
	var req struct {
		Platform        string `json:"platform"`
		Enabled         bool   `json:"enabled"`
		IntervalMinutes int    `json:"intervalMinutes"`
		RunNow          bool   `json:"runNow"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.RunNow {
		if req.Platform == "antigravity" && b.agPool != nil {
			go func() { _, _ = b.agPool.PollAll(b.ctx) }()
		}
		if req.Platform == "codex" && b.cxPool != nil {
			go func() { _ = b.cxPool.Run(b.ctx, cxtelRefreshManual(), nil) }()
		}
		b.extra.MarkWakeupRun(req.Platform)
		writeJSON(w, map[string]any{"ok": true, "config": b.extra.GetWakeup(req.Platform), "message": "Đã chạy nhiệm vụ đánh thức ngay"})
		return
	}
	cfg := b.extra.SetWakeup(req.Platform, WakeupConfig{
		Enabled:         req.Enabled,
		IntervalMinutes: req.IntervalMinutes,
	})
	writeJSON(w, map[string]any{"ok": true, "config": cfg, "message": "Đã lưu cấu hình nhiệm vụ đánh thức"})
}
