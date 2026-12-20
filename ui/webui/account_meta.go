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
	cxmodel "switchacc/internal/engines/codex/model"
)

type AccountMeta struct {
	Tags           []string `json:"tags,omitempty"`
	Note           string   `json:"note,omitempty"`
	LastSwitchedAt string   `json:"lastSwitchedAt,omitempty"`
}

type SwitchHistoryEntry struct {
	Timestamp string `json:"timestamp"`
	Platform  string `json:"platform"`
	Email     string `json:"email"`
	Trigger   string `json:"trigger"`
	Success   bool   `json:"success"`
	Message   string `json:"message"`
}

type metaStore struct {
	mu          sync.RWMutex
	metaPath    string
	historyPath string
	meta        map[string]AccountMeta // key: "<platform>:<lower_email>"
	history     []SwitchHistoryEntry
}

func newMetaStore() *metaStore {
	logsDir := storage.ResolveLogsDir()
	s := &metaStore{
		metaPath:    filepath.Join(logsDir, "account_meta.json"),
		historyPath: filepath.Join(logsDir, "switch_history.json"),
		meta:        make(map[string]AccountMeta),
	}
	s.load()
	return s
}

func metaKey(platform, id string) string {
	return strings.ToLower(strings.TrimSpace(platform)) + ":" + strings.ToLower(strings.TrimSpace(id))
}

func (s *metaStore) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if raw, err := os.ReadFile(s.metaPath); err == nil {
		_ = json.Unmarshal(raw, &s.meta)
		if s.meta == nil {
			s.meta = make(map[string]AccountMeta)
		}
	}
	if raw, err := os.ReadFile(s.historyPath); err == nil {
		_ = json.Unmarshal(raw, &s.history)
	}
}

func (s *metaStore) saveMetaLocked() {
	_ = os.MkdirAll(filepath.Dir(s.metaPath), 0o755)
	if raw, err := json.MarshalIndent(s.meta, "", "  "); err == nil {
		_ = os.WriteFile(s.metaPath, raw, 0o600)
	}
}

func (s *metaStore) saveHistoryLocked() {
	_ = os.MkdirAll(filepath.Dir(s.historyPath), 0o755)
	if raw, err := json.MarshalIndent(s.history, "", "  "); err == nil {
		_ = os.WriteFile(s.historyPath, raw, 0o600)
	}
}

func (s *metaStore) Get(platform, id string) AccountMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.meta[metaKey(platform, id)]
	if len(m.Tags) > 0 {
		m.Tags = append([]string(nil), m.Tags...)
	}
	return m
}

func (s *metaStore) importMeta(platform, id string, m AccountMeta) {
	if m.Tags != nil {
		s.SetTags(platform, id, m.Tags)
	}
	if m.Note != "" {
		s.SetNote(platform, id, m.Note)
	}
	if m.LastSwitchedAt != "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		k := metaKey(platform, id)
		v := s.meta[k]
		v.LastSwitchedAt = m.LastSwitchedAt
		s.meta[k] = v
		s.saveMetaLocked()
	}
}

func (s *metaStore) SetTags(platform, id string, tags []string) AccountMeta {
	clean := make([]string, 0, len(tags))
	seen := make(map[string]bool)
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		clean = append(clean, t)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := metaKey(platform, id)
	m := s.meta[k]
	m.Tags = clean
	s.meta[k] = m
	s.saveMetaLocked()
	return m
}

func (s *metaStore) SetNote(platform, id, note string) AccountMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := metaKey(platform, id)
	m := s.meta[k]
	m.Note = strings.TrimSpace(note)
	s.meta[k] = m
	s.saveMetaLocked()
	return m
}

func (s *metaStore) RecordSwitch(platform, email, trigger string, ok bool, msg string) {
	now := time.Now().Local().Format("02/01/2006 15:04:05")
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok {
		k := metaKey(platform, email)
		m := s.meta[k]
		m.LastSwitchedAt = now
		s.meta[k] = m
		s.saveMetaLocked()
	}
	entry := SwitchHistoryEntry{
		Timestamp: now,
		Platform:  platform,
		Email:     email,
		Trigger:   trigger,
		Success:   ok,
		Message:   msg,
	}
	s.history = append([]SwitchHistoryEntry{entry}, s.history...)
	if len(s.history) > 100 {
		s.history = s.history[:100]
	}
	s.saveHistoryLocked()
}

func (s *metaStore) ListHistory(platform string) []SwitchHistoryEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := strings.ToLower(strings.TrimSpace(platform))
	out := make([]SwitchHistoryEntry, 0, len(s.history))
	for _, h := range s.history {
		if p == "" || strings.EqualFold(h.Platform, p) {
			out = append(out, h)
		}
	}
	return out
}

func (s *metaStore) ClearHistory(platform string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		s.history = nil
	} else {
		kept := make([]SwitchHistoryEntry, 0, len(s.history))
		for _, h := range s.history {
			if !strings.EqualFold(h.Platform, p) {
				kept = append(kept, h)
			}
		}
		s.history = kept
	}
	s.saveHistoryLocked()
}

// --- HTTP Handlers on Backend ---

func (b *Backend) handleSetTags(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Platform string   `json:"platform"`
		ID       string   `json:"id"`
		Tags     []string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m := b.meta.SetTags(req.Platform, req.ID, req.Tags)
	writeJSON(w, map[string]any{"ok": true, "meta": m})
}

func (b *Backend) handleSetNote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Platform string `json:"platform"`
		ID       string `json:"id"`
		Note     string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m := b.meta.SetNote(req.Platform, req.ID, req.Note)
	writeJSON(w, map[string]any{"ok": true, "meta": m})
}

func (b *Backend) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	platform := r.URL.Query().Get("platform")
	writeJSON(w, map[string]any{"ok": true, "items": b.meta.ListHistory(platform)})
}

func (b *Backend) handleClearHistory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	b.meta.ClearHistory(req.Platform)
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleAGExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ids := req.IDs
	if len(ids) == 0 {
		if all, err := b.agMgr.Store().ListAccounts(); err == nil {
			ids = all
		}
	}
	type exportItem struct {
		Email        string   `json:"email"`
		RefreshToken string   `json:"refresh_token"`
		Tags         []string `json:"tags,omitempty"`
		Note         string   `json:"note,omitempty"`
	}
	out := make([]exportItem, 0, len(ids))
	for _, email := range ids {
		tok, err := b.agMgr.Store().GetAccount(email)
		if err != nil || tok == nil {
			continue
		}
		m := b.meta.Get("antigravity", email)
		out = append(out, exportItem{
			Email:        email,
			RefreshToken: tok.RefreshToken,
			Tags:         m.Tags,
			Note:         m.Note,
		})
	}
	raw, _ := json.MarshalIndent(out, "", "  ")
	writeJSON(w, map[string]any{"ok": true, "count": len(out), "json": string(raw)})
}

func (b *Backend) handleCodexExport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if b.cxStore == nil {
		http.Error(w, "Codex store chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	filter := make(map[string]bool)
	for _, id := range req.IDs {
		filter[strings.ToLower(strings.TrimSpace(id))] = true
	}
	all, err := b.cxStore.ListAccounts()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := make([]any, 0, len(all))
	for _, acc := range all {
		if acc == nil {
			continue
		}
		if len(filter) > 0 && !filter[strings.ToLower(strings.TrimSpace(acc.Email))] {
			continue
		}
		out = append(out, struct {
			*cxmodel.CodexAccountEnvelope
			AccountMeta
		}{acc, b.meta.Get("codex", acc.Email)})
	}
	raw, _ := json.MarshalIndent(out, "", "  ")
	writeJSON(w, map[string]any{"ok": true, "count": len(out), "json": string(raw)})
}
