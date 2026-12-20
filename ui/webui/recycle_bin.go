package webui

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"switchacc/internal/core/storage"
	agmodel "switchacc/internal/engines/antigravity/model"
	cxmodel "switchacc/internal/engines/codex/model"
	"switchacc/internal/platform/credentialio"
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
	mu         sync.RWMutex
	binPath    string
	wakeupPath string
	bin        []RecycledAccount
	wakeup     map[string]WakeupConfig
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

// Callers hold mu. Publish changes only after the atomic replacement succeeds.
func (s *extraStore) commitBinLocked(next []RecycledAccount) error {
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err = credentialio.Write(s.binPath, raw); err != nil {
		return err
	}
	s.bin = next
	return nil
}

func (s *extraStore) saveWakeupLocked() {
	_ = os.MkdirAll(filepath.Dir(s.wakeupPath), 0o755)
	if raw, err := json.MarshalIndent(s.wakeup, "", "  "); err == nil {
		_ = os.WriteFile(s.wakeupPath, raw, 0o600)
	}
}

// Persist a recoverable copy before deleting the original. Keep the previous
// snapshot until deletion succeeds, including the oldest item in a full bin.
func (s *extraStore) recycle(platform, email string, payload any, remove func() error) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.bin
	rec := RecycledAccount{ID: uuid.NewString(), Platform: platform, Email: email, DeletedAt: time.Now().Local().Format("02/01/2006 15:04:05"), Payload: raw}
	next := append([]RecycledAccount{rec}, prev...)
	if err = s.commitBinLocked(next); err != nil {
		return err
	}
	if err = remove(); err != nil {
		return errors.Join(err, s.commitBinLocked(prev))
	}
	if len(next) > 50 {
		return s.commitBinLocked(next[:50])
	}
	return nil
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

var errMissingRecycleItem = errors.New("Không tìm thấy mục trong thùng rác")

func (s *extraStore) removeItem(id string, restore func(RecycledAccount) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, rec := range s.bin {
		if rec.ID != id {
			continue
		}
		if restore != nil {
			if err := restore(rec); err != nil {
				return err
			}
		}
		return s.commitBinLocked(append(s.bin[:i:i], s.bin[i+1:]...))
	}
	return errMissingRecycleItem
}

func (s *extraStore) Empty(platform string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]RecycledAccount, 0, len(s.bin))
	for _, r := range s.bin {
		if !strings.EqualFold(r.Platform, platform) {
			kept = append(kept, r)
		}
	}
	return s.commitBinLocked(kept)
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
	var item RecycledAccount
	err := b.extra.removeItem(req.ID, func(rec RecycledAccount) error {
		item = rec
		switch rec.Platform {
		case "antigravity":
			if b.agMgr == nil {
				return errors.New("Antigravity chưa sẵn sàng")
			}
			var tok agmodel.TokenData
			if err := json.Unmarshal(rec.Payload, &tok); err != nil {
				return err
			}
			return b.agMgr.Store().SaveAccount(rec.Email, &tok)
		case "codex":
			if b.cxStore == nil {
				return errors.New("Codex chưa sẵn sàng")
			}
			var env cxmodel.CodexAccountEnvelope
			if err := json.Unmarshal(rec.Payload, &env); err != nil {
				return err
			}
			return b.cxStore.SaveAccount(rec.Email, &env)
		default:
			return errors.New("Nền tảng không hợp lệ")
		}
	})
	if err != nil {
		binError(w, err)
		return
	}
	if item.Platform == "antigravity" && b.agPool != nil {
		go func() { _, _ = b.agPool.PollAccount(b.ctx, item.Email) }()
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đã khôi phục tài khoản " + item.Email})
}

func binError(w http.ResponseWriter, err error) {
	if errors.Is(err, errMissingRecycleItem) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	http.Error(w, "Không thể cập nhật tài khoản hoặc thùng rác: "+err.Error(), http.StatusInternalServerError)
}

func (b *Backend) handleRecycleBinPurge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string `json:"id"`
		Platform string `json:"platform"`
		EmptyAll bool   `json:"emptyAll"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Dữ liệu không hợp lệ", 400)
		return
	}
	var err error
	switch {
	case req.EmptyAll && (req.Platform == "codex" || req.Platform == "antigravity"):
		err = b.extra.Empty(req.Platform)
	case !req.EmptyAll && req.ID != "":
		err = b.extra.removeItem(req.ID, nil)
	default:
		http.Error(w, "Thiếu nền tảng hoặc mã mục", 400)
		return
	}
	if err != nil {
		binError(w, err)
		return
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
