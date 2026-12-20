package webui

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"switchacc/internal/core/storage"
)

type DailyUsagePointDTO struct {
	Date        string `json:"date"`
	Label       string `json:"label"`
	TotalTokens int64  `json:"totalTokens"`
	Turns       int64  `json:"turns"`
}

type TokenUsageSummaryDTO struct {
	Platform         string               `json:"platform"`
	Range            string               `json:"range"`
	InputTokens      int64                `json:"inputTokens"`
	ReasoningTokens  int64                `json:"reasoningTokens"`
	OutputTokens     int64                `json:"outputTokens"`
	CacheReadTokens  int64                `json:"cacheReadTokens"`
	CacheWriteTokens int64                `json:"cacheWriteTokens"`
	CacheTotal       int64                `json:"cacheTotal"`
	CacheHitRate     float64              `json:"cacheHitRate"`
	TotalTokens      int64                `json:"totalTokens"`
	Turns            int64                `json:"turns"`
	Sessions         int                  `json:"sessions"`
	Daily            []DailyUsagePointDTO `json:"daily"`
	ByModel          []ModelUsageRowDTO   `json:"byModel"`
	RecentSessions   []SessionUsageRowDTO `json:"recentSessions"`
	ScannedAt        string               `json:"scannedAt"`
}

type ModelUsageRowDTO struct {
	Model           string `json:"model"`
	InputTokens     int64  `json:"inputTokens"`
	ReasoningTokens int64  `json:"reasoningTokens"`
	OutputTokens    int64  `json:"outputTokens"`
	CacheTotal      int64  `json:"cacheTotal"`
	TotalTokens     int64  `json:"totalTokens"`
	Turns           int64  `json:"turns"`
}

type SessionUsageRowDTO struct {
	ID           string `json:"id"`
	Model        string `json:"model"`
	UpdatedAt    string `json:"updatedAt"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
	CacheTotal   int64  `json:"cacheTotal"`
	TotalTokens  int64  `json:"totalTokens"`
	Turns        int64  `json:"turns"`
}

type AntigravityDesktopSettingsDTO struct {
	ChineseEnabled      bool   `json:"antigravity_desktop_chinese_enabled"`
	Layout              string `json:"antigravity_desktop_layout"`
	Permission          string `json:"antigravity_desktop_permission"`
	QuotaCapsuleEnabled bool   `json:"antigravity_desktop_quota_capsule_enabled"`
}

type desktopSettingsStore struct {
	mu   sync.RWMutex
	path string
	cfg  AntigravityDesktopSettingsDTO
}

func defaultDesktopSettings() AntigravityDesktopSettingsDTO {
	return AntigravityDesktopSettingsDTO{Layout: "software_engineering", Permission: "auto", QuotaCapsuleEnabled: true}
}

func newDesktopSettingsStore() *desktopSettingsStore {
	s := &desktopSettingsStore{
		path: filepath.Join(storage.ResolveLogsDir(), "antigravity_desktop_settings.json"),
		cfg:  defaultDesktopSettings(),
	}
	if raw, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(raw, &s.cfg)
	}
	return s
}

func (s *desktopSettingsStore) Get() AntigravityDesktopSettingsDTO {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *desktopSettingsStore) Update(patch map[string]any) AntigravityDesktopSettingsDTO {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := patch["antigravity_desktop_chinese_enabled"].(bool); ok {
		s.cfg.ChineseEnabled = v
	}
	if v, ok := patch["antigravity_desktop_layout"].(string); ok && (v == "software_engineering" || v == "knowledge_work") {
		s.cfg.Layout = v
	}
	if v, ok := patch["antigravity_desktop_permission"].(string); ok &&
		(v == "request_review" || v == "default" || v == "auto" || v == "turbo") {
		s.cfg.Permission = v
	}
	if v, ok := patch["antigravity_desktop_quota_capsule_enabled"].(bool); ok {
		s.cfg.QuotaCapsuleEnabled = v
	}
	if reset, ok := patch["restoreDefaults"].(bool); ok && reset {
		s.cfg = defaultDesktopSettings()
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0o755)
	if raw, err := json.MarshalIndent(s.cfg, "", "  "); err == nil {
		_ = os.WriteFile(s.path, raw, 0o600)
	}
	return s.cfg
}

func rangeCutoff(preset string) time.Time {
	now := time.Now()
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "today":
		y, m, d := now.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	case "7d":
		return now.AddDate(0, 0, -7)
	case "30d":
		return now.AddDate(0, 0, -30)
	case "month":
		y, m, _ := now.Date()
		return time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
	default:
		return time.Time{}
	}
}

func scanAntigravityTokenUsage(preset string) TokenUsageSummaryDTO {
	cutoff := rangeCutoff(preset)
	home, _ := os.UserHomeDir()
	roots := []string{
		filepath.Join(home, ".gemini", "antigravity", "brain"),
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
	}

	out := TokenUsageSummaryDTO{
		Platform:  "antigravity",
		Range:     preset,
		ScannedAt: time.Now().Local().Format("02/01/2006 15:04:05"),
	}
	byModel := make(map[string]*ModelUsageRowDTO)
	byDay := make(map[string]*DailyUsagePointDTO)
	var sessions []SessionUsageRowDTO

	type trLine struct {
		CreatedAt        string `json:"created_at"`
		Model            string `json:"model"`
		InputTokens      int64  `json:"input_tokens"`
		OutputTokens     int64  `json:"output_tokens"`
		ReasoningTokens  int64  `json:"reasoning_tokens"`
		ThinkingTokens   int64  `json:"thinking_tokens"`
		CacheReadTokens  int64  `json:"cache_read_tokens"`
		CacheWriteTokens int64  `json:"cache_write_tokens"`
		Content          string `json:"content"`
		Thinking         string `json:"thinking"`
	}

	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			p := filepath.Join(root, ent.Name(), ".system_generated", "logs", "transcript.jsonl")
			info, err := os.Stat(p)
			if err != nil {
				continue
			}
			if !cutoff.IsZero() && info.ModTime().Before(cutoff) {
				continue
			}
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
			var sIn, sOut, sCache, sReas, sTurns int64
			lastModel := ""
			var lastTs time.Time

			for sc.Scan() {
				line := sc.Bytes()
				if len(line) == 0 || !strings.Contains(string(line), "tokens") {
					continue
				}
				var rec trLine
				if err := json.Unmarshal(line, &rec); err != nil {
					continue
				}
				reas := rec.ReasoningTokens + rec.ThinkingTokens
				outTok := rec.OutputTokens
				if reas == 0 && len(rec.Thinking) > 0 && outTok > 0 {
					thLen := len(rec.Thinking)
					ctLen := len(rec.Content)
					if thLen+ctLen > 0 {
						reas = (outTok * int64(thLen)) / int64(thLen+ctLen)
					}
					if reas > outTok {
						reas = outTok
					}
					outTok = outTok - reas
				} else if reas > 0 && outTok >= reas {
					outTok = outTok - reas
				}
				if rec.InputTokens == 0 && outTok == 0 && rec.CacheReadTokens == 0 && rec.CacheWriteTokens == 0 && reas == 0 {
					continue
				}
				var ts time.Time
				if rec.CreatedAt != "" {
					if parsed, err := time.Parse(time.RFC3339, rec.CreatedAt); err == nil {
						ts = parsed
					}
				}
				if ts.IsZero() {
					ts = info.ModTime()
				}
				if !cutoff.IsZero() && ts.Before(cutoff) {
					continue
				}
				if ts.After(lastTs) {
					lastTs = ts
				}

				cacheTot := rec.CacheReadTokens + rec.CacheWriteTokens
				tot := rec.InputTokens + reas + outTok + cacheTot
				out.InputTokens += rec.InputTokens
				out.ReasoningTokens += reas
				out.OutputTokens += outTok
				out.CacheReadTokens += rec.CacheReadTokens
				out.CacheWriteTokens += rec.CacheWriteTokens
				out.CacheTotal += cacheTot
				out.TotalTokens += tot
				out.Turns++

				sIn += rec.InputTokens
				sOut += outTok
				sCache += cacheTot
				sReas += reas
				sTurns++

				mName := strings.TrimSpace(rec.Model)
				if mName == "" {
					mName = "antigravity"
				}
				lastModel = mName
				mr, ok := byModel[mName]
				if !ok {
					mr = &ModelUsageRowDTO{Model: mName}
					byModel[mName] = mr
				}
				mr.InputTokens += rec.InputTokens
				mr.ReasoningTokens += reas
				mr.OutputTokens += outTok
				mr.CacheTotal += cacheTot
				mr.TotalTokens += tot
				mr.Turns++

				dayKey := ts.Local().Format("2006-01-02")
				dp, ok := byDay[dayKey]
				if !ok {
					dp = &DailyUsagePointDTO{Date: dayKey, Label: ts.Local().Format("02/01")}
					byDay[dayKey] = dp
				}
				dp.TotalTokens += tot
				dp.Turns++
			}
			_ = f.Close()

			if sTurns > 0 {
				out.Sessions++
				if lastTs.IsZero() {
					lastTs = info.ModTime()
				}
				sessions = append(sessions, SessionUsageRowDTO{
					ID:           ent.Name(),
					Model:        lastModel,
					UpdatedAt:    lastTs.Local().Format("02/01/2006 15:04"),
					InputTokens:  sIn,
					OutputTokens: sOut + sReas,
					CacheTotal:   sCache,
					TotalTokens:  sIn + sReas + sOut + sCache,
					Turns:        sTurns,
				})
			}
		}
	}

	denom := out.InputTokens + out.CacheTotal
	if denom > 0 {
		out.CacheHitRate = (float64(out.CacheReadTokens) / float64(denom)) * 100.0
	}
	finalizeUsageLists(&out, byModel, byDay, sessions)
	return out
}

func scanCodexTokenUsage(preset string) TokenUsageSummaryDTO {
	cutoff := rangeCutoff(preset)
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".codex", "sessions")

	out := TokenUsageSummaryDTO{
		Platform:  "codex",
		Range:     preset,
		ScannedAt: time.Now().Local().Format("02/01/2006 15:04:05"),
	}
	byModel := make(map[string]*ModelUsageRowDTO)
	byDay := make(map[string]*DailyUsagePointDTO)
	var sessions []SessionUsageRowDTO

	type codexUsage struct {
		InputTokens           int64 `json:"input_tokens"`
		CachedInputTokens     int64 `json:"cached_input_tokens"`
		OutputTokens          int64 `json:"output_tokens"`
		ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
		TotalTokens           int64 `json:"total_tokens"`
	}
	type codexLine struct {
		Timestamp string `json:"timestamp"`
		Type      string `json:"type"`
		Payload   struct {
			Type  string `json:"type"`
			Model string `json:"model"`
			Info  *struct {
				LastTokenUsage  *codexUsage `json:"last_token_usage"`
				TotalTokenUsage *codexUsage `json:"total_token_usage"`
			} `json:"info"`
		} `json:"payload"`
	}

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if !cutoff.IsZero() && info.ModTime().Before(cutoff) {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()

		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		var session SessionUsageRowDTO
		session.ID = strings.TrimSuffix(d.Name(), ".jsonl")
		sessionModel := "codex"
		var lastTs time.Time
		var previous codexUsage
		var haveTotal bool
		for sc.Scan() {
			raw := sc.Bytes()
			if !strings.Contains(string(raw), "token_count") && !strings.Contains(string(raw), "session_meta") && !strings.Contains(string(raw), "turn_context") {
				continue
			}
			var rec codexLine
			if json.Unmarshal(raw, &rec) != nil {
				continue
			}
			if rec.Payload.Model != "" {
				sessionModel = rec.Payload.Model
			}
			if rec.Payload.Type != "token_count" || rec.Payload.Info == nil {
				continue
			}
			usage := rec.Payload.Info
			var u codexUsage
			if usage.LastTokenUsage != nil {
				u = *usage.LastTokenUsage
			} else if usage.TotalTokenUsage != nil {
				u = *usage.TotalTokenUsage
				if haveTotal && u.InputTokens >= previous.InputTokens && u.OutputTokens >= previous.OutputTokens {
					u.InputTokens -= previous.InputTokens
					u.CachedInputTokens -= previous.CachedInputTokens
					u.OutputTokens -= previous.OutputTokens
					u.ReasoningOutputTokens -= previous.ReasoningOutputTokens
					u.TotalTokens -= previous.TotalTokens
				}
			} else {
				continue
			}
			if usage.TotalTokenUsage != nil {
				if haveTotal && previous == *usage.TotalTokenUsage {
					continue
				}
				previous = *usage.TotalTokenUsage
				haveTotal = true
			}
			ts, err := time.Parse(time.RFC3339Nano, rec.Timestamp)
			if err != nil {
				ts = info.ModTime()
			}
			if !cutoff.IsZero() && ts.Before(cutoff) {
				continue
			}
			// Cached input and reasoning are subsets of input and output respectively.
			cached := max(int64(0), min(u.InputTokens, u.CachedInputTokens))
			input := max(int64(0), u.InputTokens-cached)
			reasoning := max(int64(0), min(u.OutputTokens, u.ReasoningOutputTokens))
			output := max(int64(0), u.OutputTokens-reasoning)
			total := u.TotalTokens
			if total <= 0 {
				total = input + cached + output + reasoning
			}
			if total == 0 {
				continue
			}
			out.InputTokens += input
			out.OutputTokens += output
			out.ReasoningTokens += reasoning
			out.CacheReadTokens += cached
			out.CacheTotal += cached
			out.TotalTokens += total
			out.Turns++
			mr := byModel[sessionModel]
			if mr == nil {
				mr = &ModelUsageRowDTO{Model: sessionModel}
				byModel[sessionModel] = mr
			}
			mr.InputTokens += input
			mr.OutputTokens += output
			mr.ReasoningTokens += reasoning
			mr.CacheTotal += cached
			mr.TotalTokens += total
			mr.Turns++
			day := ts.Local().Format("2006-01-02")
			dp := byDay[day]
			if dp == nil {
				dp = &DailyUsagePointDTO{Date: day, Label: ts.Local().Format("02/01")}
				byDay[day] = dp
			}
			dp.TotalTokens += total
			dp.Turns++
			if ts.After(lastTs) {
				lastTs = ts
				session.Model = sessionModel
			}
			session.InputTokens += input
			session.OutputTokens += output + reasoning
			session.CacheTotal += cached
			session.TotalTokens += total
			session.Turns++
		}
		if session.Turns > 0 {
			session.UpdatedAt = lastTs.Local().Format("02/01/2006 15:04")
			sessions = append(sessions, session)
			out.Sessions++
		}
		return nil
	})

	denom := out.InputTokens + out.CacheTotal
	if denom > 0 {
		out.CacheHitRate = (float64(out.CacheReadTokens) / float64(denom)) * 100.0
	}
	finalizeUsageLists(&out, byModel, byDay, sessions)
	return out
}

func finalizeUsageLists(out *TokenUsageSummaryDTO, byModel map[string]*ModelUsageRowDTO, byDay map[string]*DailyUsagePointDTO, sessions []SessionUsageRowDTO) {
	days := make([]DailyUsagePointDTO, 0, len(byDay))
	for _, d := range byDay {
		days = append(days, *d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	if len(days) > 14 {
		days = days[len(days)-14:]
	}
	out.Daily = days

	models := make([]ModelUsageRowDTO, 0, len(byModel))
	for _, m := range byModel {
		models = append(models, *m)
	}
	sort.Slice(models, func(i, j int) bool { return models[i].TotalTokens > models[j].TotalTokens })
	out.ByModel = models

	sort.Slice(sessions, func(i, j int) bool { return sessions[i].TotalTokens > sessions[j].TotalTokens })
	if len(sessions) > 25 {
		sessions = sessions[:25]
	}
	out.RecentSessions = sessions
}

// --- HTTP Handlers ---

type cachedTokenUsage struct {
	data      TokenUsageSummaryDTO
	fetchedAt time.Time
}

var (
	tokenUsageCacheMu sync.RWMutex
	tokenUsageCache   = map[string]cachedTokenUsage{}
)

func (b *Backend) handleTokenUsage(w http.ResponseWriter, r *http.Request) {
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if platform != "codex" {
		platform = "antigravity"
	}
	preset := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("range")))
	if preset == "" {
		preset = "30d"
	}
	force := r.URL.Query().Get("force") == "1"
	key := platform + ":" + preset

	if !force {
		tokenUsageCacheMu.RLock()
		if entry, ok := tokenUsageCache[key]; ok && time.Since(entry.fetchedAt) < 45*time.Second {
			tokenUsageCacheMu.RUnlock()
			writeJSON(w, entry.data)
			return
		}
		tokenUsageCacheMu.RUnlock()
	}

	var res TokenUsageSummaryDTO
	if platform == "codex" {
		res = scanCodexTokenUsage(preset)
	} else {
		res = scanAntigravityTokenUsage(preset)
	}

	tokenUsageCacheMu.Lock()
	tokenUsageCache[key] = cachedTokenUsage{data: res, fetchedAt: time.Now()}
	tokenUsageCacheMu.Unlock()
	writeJSON(w, res)
}

func (b *Backend) handleDesktopSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, b.desktopCfg.Get())
		return
	}
	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, b.desktopCfg.Update(patch))
}
