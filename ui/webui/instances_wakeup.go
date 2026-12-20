package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"switchacc/internal/core/storage"
	agtel "switchacc/internal/engines/antigravity/telemetry"
)

type InstanceProfileDTO struct {
	ID          string `json:"id"`
	Platform    string `json:"platform"`
	Name        string `json:"name"`
	DataDir     string `json:"dataDir"`
	BindAccount string `json:"bindAccount"`
	ExtraArgs   string `json:"extraArgs"`
	IsDefault   bool   `json:"isDefault"`
	Running     bool   `json:"running"`
	CreatedAt   string `json:"createdAt"`
}

type WakeupTaskDTO struct {
	ID              string   `json:"id"`
	Platform        string   `json:"platform"`
	Name            string   `json:"name"`
	Enabled         bool     `json:"enabled"`
	TriggerMode     string   `json:"triggerMode"` // scheduled | quota_reset | startup
	IntervalMinutes int      `json:"intervalMinutes"`
	Model           string   `json:"model"`
	Prompt          string   `json:"prompt"`
	Accounts        []string `json:"accounts"`
	LastRunAt       string   `json:"lastRunAt"`
	LastStatus      string   `json:"lastStatus"`
}

type AccountGroupDTO struct {
	ID       string   `json:"id"`
	Platform string   `json:"platform"`
	Name     string   `json:"name"`
	Accounts []string `json:"accounts"`
}

type CodexProviderDTO struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	WireAPI string `json:"wireApi"`
	Enabled bool   `json:"enabled"`
}

type WakeupHistoryDTO struct {
	Timestamp string `json:"timestamp"`
	Platform  string `json:"platform"`
	TaskName  string `json:"taskName"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
}

type suiteStore struct {
	mu            sync.RWMutex
	instancesPath string
	tasksPath     string
	groupsPath    string
	providersPath string
	wkHistPath    string
	instances     []InstanceProfileDTO
	tasks         []WakeupTaskDTO
	groups        []AccountGroupDTO
	providers     []CodexProviderDTO
	wkHist        []WakeupHistoryDTO
}

func newSuiteStore() *suiteStore {
	logsDir := storage.ResolveLogsDir()
	s := &suiteStore{
		instancesPath: filepath.Join(logsDir, "instances.json"),
		tasksPath:     filepath.Join(logsDir, "wakeup_tasks_list.json"),
		groupsPath:    filepath.Join(logsDir, "account_groups.json"),
		providersPath: filepath.Join(logsDir, "codex_providers.json"),
		wkHistPath:    filepath.Join(logsDir, "wakeup_history.json"),
		providers: []CodexProviderDTO{
			{
				ID:      "openai_official",
				Name:    "OpenAI Official",
				BaseURL: "https://api.openai.com/v1",
				WireAPI: "responses",
				Enabled: true,
			},
		},
	}
	s.load()
	return s
}

func (s *suiteStore) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if raw, err := os.ReadFile(s.instancesPath); err == nil {
		_ = json.Unmarshal(raw, &s.instances)
	}
	if raw, err := os.ReadFile(s.tasksPath); err == nil {
		_ = json.Unmarshal(raw, &s.tasks)
	}
	if raw, err := os.ReadFile(s.groupsPath); err == nil {
		_ = json.Unmarshal(raw, &s.groups)
	}
	if raw, err := os.ReadFile(s.providersPath); err == nil {
		var p []CodexProviderDTO
		if json.Unmarshal(raw, &p) == nil && len(p) > 0 {
			s.providers = p
		}
	}
	if raw, err := os.ReadFile(s.wkHistPath); err == nil {
		_ = json.Unmarshal(raw, &s.wkHist)
	}
}

func (s *suiteStore) saveInstancesLocked() {
	_ = os.MkdirAll(filepath.Dir(s.instancesPath), 0o755)
	if raw, err := json.MarshalIndent(s.instances, "", "  "); err == nil {
		_ = os.WriteFile(s.instancesPath, raw, 0o600)
	}
}

func (s *suiteStore) saveTasksLocked() {
	_ = os.MkdirAll(filepath.Dir(s.tasksPath), 0o755)
	if raw, err := json.MarshalIndent(s.tasks, "", "  "); err == nil {
		_ = os.WriteFile(s.tasksPath, raw, 0o600)
	}
}

func (b *Backend) listInstances(platform string) []InstanceProfileDTO {
	b.suite.mu.RLock()
	custom := append([]InstanceProfileDTO(nil), b.suite.instances...)
	b.suite.mu.RUnlock()

	p := strings.ToLower(strings.TrimSpace(platform))
	defaultDir := b.agStoreDir
	defaultRunning := false
	defaultName := "Phiên bản mặc định (Antigravity)"
	defaultBind := ""

	if p == "codex" {
		defaultDir = b.cxStoreDir
		defaultRunning = b.cxDesktopOn
		defaultName = "Phiên bản mặc định (Codex)"
		if b.cxMgr != nil {
			if em, err := b.cxMgr.GetActiveEmail(); err == nil {
				defaultBind = em
			}
		}
	} else {
		b.mu.RLock()
		if b.agOverview != nil {
			defaultRunning = b.agOverview.LanguageServerRunning || b.agOverview.CLIRunning
			defaultBind = b.agOverview.ActiveEmail
		}
		b.mu.RUnlock()
	}

	out := []InstanceProfileDTO{
		{
			ID:          p + "-default",
			Platform:    p,
			Name:        defaultName,
			DataDir:     defaultDir,
			BindAccount: defaultBind,
			IsDefault:   true,
			Running:     defaultRunning,
			CreatedAt:   "Mặc định hệ thống",
		},
	}
	for _, it := range custom {
		if strings.EqualFold(it.Platform, p) {
			out = append(out, it)
		}
	}
	return out
}

func (b *Backend) newProfileDir(platform string) (string, error) {
	base := b.agStoreDir
	if platform == "codex" {
		base = b.cxStoreDir
	}
	if platform != "codex" && platform != "antigravity" {
		return "", errors.New("Nền tảng không hợp lệ")
	}
	parent := filepath.Join(filepath.Dir(base), "instances", platform)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, "profile_")
}

func (b *Backend) handleInstances(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		platform := r.URL.Query().Get("platform")
		writeJSON(w, map[string]any{"ok": true, "items": b.listInstances(platform)})
		return
	}
	var req struct {
		Action      string `json:"action"` // create | update | delete | openDir
		ID          string `json:"id"`
		Platform    string `json:"platform"`
		Name        string `json:"name"`
		DataDir     string `json:"dataDir"`
		BindAccount string `json:"bindAccount"`
		ExtraArgs   string `json:"extraArgs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p := strings.ToLower(strings.TrimSpace(req.Platform))
	if p == "" {
		p = "antigravity"
	}

	switch req.Action {
	case "openDir":
		dir := strings.TrimSpace(req.DataDir)
		if dir == "" {
			if p == "codex" {
				dir = b.cxStoreDir
			} else {
				dir = b.agStoreDir
			}
		}
		if dir != "" {
			_ = os.MkdirAll(dir, 0o755)
			if runtime.GOOS == "windows" {
				_ = exec.Command("explorer.exe", dir).Start()
			}
		}
		writeJSON(w, map[string]any{"ok": true})
		return

	case "create":
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = fmt.Sprintf("Instance %d", time.Now().Unix()%1000)
		}
		dir := strings.TrimSpace(req.DataDir)
		if dir == "" {
			var err error
			dir, err = b.newProfileDir(p)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
		} else if err := os.MkdirAll(dir, 0700); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		item := InstanceProfileDTO{
			ID:          fmt.Sprintf("%s-%d", p, time.Now().UnixNano()),
			Platform:    p,
			Name:        name,
			DataDir:     dir,
			BindAccount: strings.TrimSpace(req.BindAccount),
			ExtraArgs:   strings.TrimSpace(req.ExtraArgs),
			CreatedAt:   time.Now().Local().Format("02/01/2006 15:04"),
		}
		b.suite.mu.Lock()
		b.suite.instances = append(b.suite.instances, item)
		b.suite.saveInstancesLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listInstances(p), "message": "Đã tạo phiên bản " + name})
		return

	case "update":
		b.suite.mu.Lock()
		for i := range b.suite.instances {
			if b.suite.instances[i].ID == req.ID {
				if strings.TrimSpace(req.Name) != "" {
					b.suite.instances[i].Name = strings.TrimSpace(req.Name)
				}
				if strings.TrimSpace(req.DataDir) != "" {
					b.suite.instances[i].DataDir = strings.TrimSpace(req.DataDir)
				}
				b.suite.instances[i].BindAccount = strings.TrimSpace(req.BindAccount)
				b.suite.instances[i].ExtraArgs = strings.TrimSpace(req.ExtraArgs)
				break
			}
		}
		b.suite.saveInstancesLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listInstances(p), "message": "Đã cập nhật phiên bản"})
		return

	case "duplicate":
		var copyOf *InstanceProfileDTO
		for _, it := range b.listInstances(p) {
			if it.ID == req.ID {
				copyOf = &it
				break
			}
		}
		if copyOf == nil {
			http.Error(w, "Không tìm thấy phiên bản", 404)
			return
		}
		dir, err := b.newProfileDir(p)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		cp := *copyOf
		cp.ID = fmt.Sprintf("%s-%d", p, time.Now().UnixNano())
		cp.DataDir = dir
		cp.Name += " (Bản sao)"
		cp.IsDefault = false
		cp.Running = false
		cp.CreatedAt = time.Now().Local().Format("02/01/2006 15:04")
		b.suite.mu.Lock()
		b.suite.instances = append(b.suite.instances, cp)
		b.suite.saveInstancesLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listInstances(p), "message": "Đã nhân bản cấu hình với thư mục dữ liệu riêng"})
		return
	case "delete":
		b.suite.mu.Lock()
		kept := make([]InstanceProfileDTO, 0, len(b.suite.instances))
		for _, it := range b.suite.instances {
			if it.ID != req.ID {
				kept = append(kept, it)
			}
		}
		b.suite.instances = kept
		b.suite.saveInstancesLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listInstances(p), "message": "Đã xóa phiên bản"})
		return
	}

	writeJSON(w, map[string]any{"ok": true, "items": b.listInstances(p)})
}

func (b *Backend) listWakeupTasks(platform string) []WakeupTaskDTO {
	b.suite.mu.RLock()
	defer b.suite.mu.RUnlock()
	p := strings.ToLower(strings.TrimSpace(platform))
	out := make([]WakeupTaskDTO, 0)
	for _, t := range b.suite.tasks {
		if p == "" || strings.EqualFold(t.Platform, p) {
			out = append(out, t)
		}
	}
	return out
}

// Refresh only the accounts selected for this task. Do not hold the store lock during I/O.
func (b *Backend) refreshTask(ctx context.Context, task WakeupTaskDTO) error {
	if len(task.Accounts) == 0 {
		return errors.New("Nhiệm vụ chưa có tài khoản")
	}
	failed := 0
	for _, email := range task.Accounts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if task.Platform == "codex" {
			if b.cxPool == nil {
				return errors.New("Codex chưa sẵn sàng")
			}
			q, err := b.cxPool.PollAccount(ctx, email)
			if err != nil || q == nil || q.IsError {
				failed++
			}
		} else {
			if b.agPool == nil {
				return errors.New("Antigravity chưa sẵn sàng")
			}
			q, err := b.agPool.PollAccount(ctx, email)
			if err != nil || q == nil || (q.Status != agtel.QuotaStatusHealthy && q.Status != agtel.QuotaStatusDepleted) {
				failed++
			}
		}
	}
	if failed > 0 {
		return fmt.Errorf("Không thể làm mới %d/%d tài khoản", failed, len(task.Accounts))
	}
	return nil
}

func (b *Backend) handleWakeupTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		platform := r.URL.Query().Get("platform")
		writeJSON(w, map[string]any{"ok": true, "items": b.listWakeupTasks(platform)})
		return
	}
	var req struct {
		Action          string   `json:"action"` // create | toggle | delete | run
		ID              string   `json:"id"`
		Platform        string   `json:"platform"`
		Name            string   `json:"name"`
		Enabled         bool     `json:"enabled"`
		TriggerMode     string   `json:"triggerMode"`
		IntervalMinutes int      `json:"intervalMinutes"`
		Model           string   `json:"model"`
		Prompt          string   `json:"prompt"`
		Accounts        []string `json:"accounts"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p := strings.ToLower(strings.TrimSpace(req.Platform))
	if p == "" {
		p = "antigravity"
	}

	switch req.Action {
	case "create":
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "Nhiệm vụ đánh thức định kỳ"
		}
		mode := req.TriggerMode
		if mode == "" {
			mode = "scheduled"
		}
		iv := req.IntervalMinutes
		if iv < 1 {
			iv = 30
		}
		prompt := strings.TrimSpace(req.Prompt)
		if prompt == "" {
			prompt = "hi"
		}
		task := WakeupTaskDTO{
			ID:              fmt.Sprintf("wk-%d", time.Now().UnixNano()),
			Platform:        p,
			Name:            name,
			Enabled:         true,
			TriggerMode:     mode,
			IntervalMinutes: iv,
			Model:           req.Model,
			Prompt:          prompt,
			Accounts:        req.Accounts,
			LastStatus:      "Chưa chạy",
		}
		b.suite.mu.Lock()
		b.suite.tasks = append(b.suite.tasks, task)
		b.suite.saveTasksLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listWakeupTasks(p), "message": "Đã tạo nhiệm vụ " + name})
		return

	case "toggle":
		b.suite.mu.Lock()
		for i := range b.suite.tasks {
			if b.suite.tasks[i].ID == req.ID {
				b.suite.tasks[i].Enabled = !b.suite.tasks[i].Enabled
				break
			}
		}
		b.suite.saveTasksLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listWakeupTasks(p)})
		return

	case "delete":
		b.suite.mu.Lock()
		kept := make([]WakeupTaskDTO, 0, len(b.suite.tasks))
		for _, t := range b.suite.tasks {
			if t.ID != req.ID {
				kept = append(kept, t)
			}
		}
		b.suite.tasks = kept
		b.suite.saveTasksLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listWakeupTasks(p), "message": "Đã xóa nhiệm vụ"})
		return

	case "run":
		var task WakeupTaskDTO
		for _, t := range b.listWakeupTasks(p) {
			if t.ID == req.ID {
				task = t
				break
			}
		}
		if task.ID == "" {
			http.Error(w, "Không tìm thấy nhiệm vụ", http.StatusNotFound)
			return
		}
		err := b.refreshTask(r.Context(), task)
		status, detail := "Thành công", "Đã làm mới hạn mức"
		if err != nil {
			status = "Thất bại"
			detail = err.Error()
		}
		now := time.Now().Local().Format("02/01/2006 15:04:05")
		b.suite.mu.Lock()
		for i := range b.suite.tasks {
			if b.suite.tasks[i].ID == task.ID {
				b.suite.tasks[i].LastRunAt = now
				b.suite.tasks[i].LastStatus = status
				break
			}
		}
		b.suite.wkHist = append([]WakeupHistoryDTO{{Timestamp: now, Platform: p, TaskName: task.Name, Status: status, Detail: detail}}, b.suite.wkHist...)
		if len(b.suite.wkHist) > 80 {
			b.suite.wkHist = b.suite.wkHist[:80]
		}
		_ = os.MkdirAll(filepath.Dir(b.suite.wkHistPath), 0o755)
		if raw, err := json.MarshalIndent(b.suite.wkHist, "", "  "); err == nil {
			_ = os.WriteFile(b.suite.wkHistPath, raw, 0o600)
		}
		b.suite.saveTasksLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": err == nil, "items": b.listWakeupTasks(p), "message": detail})
		return

	case "update":
		b.suite.mu.Lock()
		for i := range b.suite.tasks {
			if b.suite.tasks[i].ID == req.ID {
				if strings.TrimSpace(req.Name) != "" {
					b.suite.tasks[i].Name = strings.TrimSpace(req.Name)
				}
				if req.TriggerMode != "" {
					b.suite.tasks[i].TriggerMode = req.TriggerMode
				}
				if req.IntervalMinutes > 0 {
					b.suite.tasks[i].IntervalMinutes = req.IntervalMinutes
				}
				if req.Accounts != nil {
					b.suite.tasks[i].Accounts = req.Accounts
				}
				if req.Model != "" {
					b.suite.tasks[i].Model = req.Model
				}
				if strings.TrimSpace(req.Prompt) != "" {
					b.suite.tasks[i].Prompt = strings.TrimSpace(req.Prompt)
				}
				break
			}
		}
		b.suite.saveTasksLocked()
		b.suite.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "items": b.listWakeupTasks(p), "message": "Đã cập nhật nhiệm vụ"})
		return
	}

	writeJSON(w, map[string]any{"ok": true, "items": b.listWakeupTasks(p)})
}

func (b *Backend) handleWakeupHistory(w http.ResponseWriter, r *http.Request) {
	p := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	b.suite.mu.RLock()
	out := make([]WakeupHistoryDTO, 0)
	for _, h := range b.suite.wkHist {
		if p == "" || strings.EqualFold(h.Platform, p) {
			out = append(out, h)
		}
	}
	b.suite.mu.RUnlock()
	writeJSON(w, map[string]any{"ok": true, "items": out})
}

func (b *Backend) handleAccountGroups(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		p := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
		b.suite.mu.RLock()
		out := make([]AccountGroupDTO, 0)
		for _, g := range b.suite.groups {
			if p == "" || strings.EqualFold(g.Platform, p) {
				out = append(out, g)
			}
		}
		b.suite.mu.RUnlock()
		writeJSON(w, map[string]any{"ok": true, "items": out})
		return
	}
	var req struct {
		Action   string   `json:"action"` // create | delete
		ID       string   `json:"id"`
		Platform string   `json:"platform"`
		Name     string   `json:"name"`
		Accounts []string `json:"accounts"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	p := strings.ToLower(strings.TrimSpace(req.Platform))
	b.suite.mu.Lock()
	if req.Action == "create" && strings.TrimSpace(req.Name) != "" {
		b.suite.groups = append(b.suite.groups, AccountGroupDTO{
			ID:       fmt.Sprintf("grp-%d", time.Now().UnixNano()),
			Platform: p,
			Name:     strings.TrimSpace(req.Name),
			Accounts: req.Accounts,
		})
	} else if req.Action == "delete" {
		kept := make([]AccountGroupDTO, 0, len(b.suite.groups))
		for _, g := range b.suite.groups {
			if g.ID != req.ID {
				kept = append(kept, g)
			}
		}
		b.suite.groups = kept
	}
	_ = os.MkdirAll(filepath.Dir(b.suite.groupsPath), 0o755)
	if raw, err := json.MarshalIndent(b.suite.groups, "", "  "); err == nil {
		_ = os.WriteFile(b.suite.groupsPath, raw, 0o600)
	}
	out := make([]AccountGroupDTO, 0)
	for _, g := range b.suite.groups {
		if p == "" || strings.EqualFold(g.Platform, p) {
			out = append(out, g)
		}
	}
	b.suite.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true, "items": out})
}

func (b *Backend) handleCodexProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		b.suite.mu.RLock()
		out := append([]CodexProviderDTO(nil), b.suite.providers...)
		b.suite.mu.RUnlock()
		writeJSON(w, map[string]any{"ok": true, "items": out})
		return
	}
	var req struct {
		Action  string `json:"action"` // create | delete | toggle
		ID      string `json:"id"`
		Name    string `json:"name"`
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		WireAPI string `json:"wireApi"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	b.suite.mu.Lock()
	switch req.Action {
	case "create":
		wire := req.WireAPI
		if wire == "" {
			wire = "responses"
		}
		b.suite.providers = append(b.suite.providers, CodexProviderDTO{
			ID:      fmt.Sprintf("prov-%d", time.Now().UnixNano()),
			Name:    strings.TrimSpace(req.Name),
			BaseURL: strings.TrimSpace(req.BaseURL),
			APIKey:  strings.TrimSpace(req.APIKey),
			WireAPI: wire,
			Enabled: true,
		})
	case "toggle":
		for i := range b.suite.providers {
			if b.suite.providers[i].ID == req.ID {
				b.suite.providers[i].Enabled = !b.suite.providers[i].Enabled
				break
			}
		}
	case "delete":
		kept := make([]CodexProviderDTO, 0, len(b.suite.providers))
		for _, pr := range b.suite.providers {
			if pr.ID != req.ID {
				kept = append(kept, pr)
			}
		}
		b.suite.providers = kept
	}
	_ = os.MkdirAll(filepath.Dir(b.suite.providersPath), 0o755)
	if raw, err := json.MarshalIndent(b.suite.providers, "", "  "); err == nil {
		_ = os.WriteFile(b.suite.providersPath, raw, 0o600)
	}
	out := append([]CodexProviderDTO(nil), b.suite.providers...)
	b.suite.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true, "items": out})
}

func (b *Backend) handleVerificationRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Platform string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	p := strings.ToLower(strings.TrimSpace(req.Platform))
	if p == "codex" {
		if b.cxPool != nil {
			_ = b.cxPool.Run(b.ctx, cxtelRefreshManual(), nil)
		}
		writeJSON(w, map[string]any{"ok": true, "message": "Đã kiểm tra trạng thái xác minh toàn bộ tài khoản Codex"})
		return
	}
	if b.agPool != nil {
		_, _ = b.agPool.PollAll(b.ctx)
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đã kiểm tra trạng thái xác minh toàn bộ tài khoản Antigravity"})
}
