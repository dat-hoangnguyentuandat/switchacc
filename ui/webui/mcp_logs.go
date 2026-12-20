package webui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"switchacc/internal/core/storage"
)

type McpServerDTO struct {
	Name        string            `json:"name"`
	Transport   string            `json:"transport"` // stdio | http
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	URL         string            `json:"url,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Targets     []string          `json:"targets"` // currently enabled targets: antigravity | antigravity-cli | codex
	LastTargets []string          `json:"lastTargets,omitempty"`
	Enabled     bool              `json:"enabled"`
	Source      string            `json:"source"`
}

type mcpTargetSpec struct {
	target string
	path   string
	format string // json | toml
}

func mcpTargetSpecs() []mcpTargetSpec {
	home, _ := os.UserHomeDir()
	return []mcpTargetSpec{
		{target: "antigravity", path: filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"), format: "json"},
		{target: "antigravity", path: filepath.Join(home, ".gemini", "config", "mcp_config.json"), format: "json"},
		{target: "antigravity-cli", path: filepath.Join(home, ".gemini", "antigravity-cli", "mcp_config.json"), format: "json"},
		{target: "codex", path: filepath.Join(home, ".codex", "config.toml"), format: "toml"},
	}
}

func primaryMcpWriteTargets() []mcpTargetSpec {
	home, _ := os.UserHomeDir()
	return []mcpTargetSpec{
		{target: "antigravity", path: filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"), format: "json"},
		{target: "antigravity-cli", path: filepath.Join(home, ".gemini", "antigravity-cli", "mcp_config.json"), format: "json"},
		{target: "codex", path: filepath.Join(home, ".codex", "config.toml"), format: "toml"},
	}
}

func mcpRegistryPath() string {
	return filepath.Join(storage.ResolveLogsDir(), "mcp_registry.json")
}

func loadMcpRegistry() map[string]McpServerDTO {
	out := map[string]McpServerDTO{}
	raw, err := os.ReadFile(mcpRegistryPath())
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func saveMcpRegistry(reg map[string]McpServerDTO) {
	_ = os.MkdirAll(storage.ResolveLogsDir(), 0o755)
	if out, err := json.MarshalIndent(reg, "", "  "); err == nil {
		_ = os.WriteFile(mcpRegistryPath(), out, 0o600)
	}
}

func resolveCeoKitBinaryPath() string {
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		return exe
	}
	return "switchacc.exe"
}

func readMcpJSONFile(path string) map[string]map[string]any {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	ms, _ := doc["mcpServers"].(map[string]any)
	if ms == nil {
		return nil
	}
	out := make(map[string]map[string]any, len(ms))
	for k, v := range ms {
		if m, ok := v.(map[string]any); ok {
			out[k] = m
		}
	}
	return out
}

func readMcpTOMLFile(path string) map[string]map[string]any {
	raw, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var doc map[string]any
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	ms, _ := doc["mcp_servers"].(map[string]any)
	if ms == nil {
		return nil
	}
	out := make(map[string]map[string]any, len(ms))
	for k, v := range ms {
		if m, ok := v.(map[string]any); ok {
			out[k] = m
		}
	}
	return out
}

func appendUniqueTarget(targets []string, t string) []string {
	for _, existing := range targets {
		if existing == t {
			return targets
		}
	}
	return append(targets, t)
}

func listAllMcpServers() []McpServerDTO {
	merged := make(map[string]*McpServerDTO)
	for _, spec := range mcpTargetSpecs() {
		var servers map[string]map[string]any
		if spec.format == "toml" {
			servers = readMcpTOMLFile(spec.path)
		} else {
			servers = readMcpJSONFile(spec.path)
		}
		for name, cfg := range servers {
			existing, ok := merged[name]
			if !ok {
				cmd, _ := cfg["command"].(string)
				urlStr, _ := cfg["serverUrl"].(string)
				if urlStr == "" {
					urlStr, _ = cfg["url"].(string)
				}
				transport := "stdio"
				if urlStr != "" && cmd == "" {
					transport = "http"
				}
				var args []string
				if rawArgs, ok := cfg["args"].([]any); ok {
					for _, a := range rawArgs {
						if s, ok := a.(string); ok {
							args = append(args, s)
						}
					}
				} else if rawArgsStr, ok := cfg["args"].([]string); ok {
					args = append(args, rawArgsStr...)
				}
				envMap := map[string]string{}
				if rawEnv, ok := cfg["env"].(map[string]any); ok {
					for ek, ev := range rawEnv {
						envMap[ek] = fmt.Sprint(ev)
					}
				}
				existing = &McpServerDTO{
					Name:      name,
					Transport: transport,
					Command:   cmd,
					Args:      args,
					URL:       urlStr,
					Env:       envMap,
					Targets:   []string{spec.target},
					Enabled:   true,
					Source:    spec.path,
				}
				merged[name] = existing
			} else {
				existing.Targets = appendUniqueTarget(existing.Targets, spec.target)
			}
		}
	}

	// Merge disabled MCP servers saved in local registry so toggled-off servers remain visible and re-enableable.
	reg := loadMcpRegistry()
	for name, saved := range reg {
		if live, ok := merged[name]; ok {
			live.LastTargets = saved.LastTargets
			continue
		}
		savedCopy := saved
		savedCopy.Name = name
		savedCopy.Targets = []string{}
		savedCopy.Enabled = false
		merged[name] = &savedCopy
	}

	// Ensure ceo-kit is always available as a standard MCP entry even when toggled off.
	if _, exists := merged["ceo-kit"]; !exists {
		merged["ceo-kit"] = &McpServerDTO{
			Name:        "ceo-kit",
			Transport:   "stdio",
			Command:     resolveCeoKitBinaryPath(),
			Args:        []string{"mcp"},
			Targets:     []string{},
			LastTargets: []string{"antigravity", "antigravity-cli", "codex"},
			Enabled:     false,
			Source:      "built-in",
		}
	}

	out := make([]McpServerDTO, 0, len(merged))
	for _, v := range merged {
		sort.Strings(v.Targets)
		v.Enabled = len(v.Targets) > 0
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func saveMcpToJSON(path string, srv McpServerDTO) error {
	var doc map[string]any
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &doc)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	ms, _ := doc["mcpServers"].(map[string]any)
	if ms == nil {
		ms = map[string]any{}
	}

	entry := map[string]any{}
	if srv.Transport == "http" && strings.TrimSpace(srv.URL) != "" {
		entry["serverUrl"] = strings.TrimSpace(srv.URL)
	} else {
		entry["command"] = strings.TrimSpace(srv.Command)
		if len(srv.Args) > 0 {
			entry["args"] = srv.Args
		}
	}
	if len(srv.Env) > 0 {
		entry["env"] = srv.Env
	}

	ms[srv.Name] = entry
	doc["mcpServers"] = ms
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}

func saveMcpToTOML(path string, srv McpServerDTO) error {
	root := make(map[string]any)
	if raw, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := toml.Unmarshal(raw, &root); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
	}
	servers, _ := root["mcp_servers"].(map[string]any)
	if servers == nil {
		servers = make(map[string]any)
	}

	entry := map[string]any{}
	if srv.Transport == "http" && strings.TrimSpace(srv.URL) != "" {
		entry["url"] = strings.TrimSpace(srv.URL)
	} else {
		entry["command"] = strings.TrimSpace(srv.Command)
		if len(srv.Args) > 0 {
			entry["args"] = srv.Args
		}
	}
	if len(srv.Env) > 0 {
		entry["env"] = srv.Env
	}

	servers[srv.Name] = entry
	root["mcp_servers"] = servers
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	encoded, err := toml.Marshal(root)
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o600)
}

func deleteMcpFromJSON(path, name string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return
	}
	ms, _ := doc["mcpServers"].(map[string]any)
	if ms == nil {
		return
	}
	if _, ok := ms[name]; ok {
		delete(ms, name)
		doc["mcpServers"] = ms
		if out, err := json.MarshalIndent(doc, "", "  "); err == nil {
			_ = os.WriteFile(path, out, 0o600)
		}
	}
}

func deleteMcpFromTOML(path, name string) {
	raw, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var root map[string]any
	if err := toml.Unmarshal(raw, &root); err != nil {
		return
	}
	servers, _ := root["mcp_servers"].(map[string]any)
	if servers == nil {
		return
	}
	if _, ok := servers[name]; ok {
		delete(servers, name)
		root["mcp_servers"] = servers
		if encoded, err := toml.Marshal(root); err == nil {
			_ = os.WriteFile(path, encoded, 0o600)
		}
	}
}

func applyMcpTargets(srv McpServerDTO, enabledTargets []string) error {
	targetSet := map[string]bool{}
	for _, t := range enabledTargets {
		targetSet[t] = true
	}

	// Remove from any target not in targetSet across all known config paths.
	for _, spec := range mcpTargetSpecs() {
		if !targetSet[spec.target] {
			if spec.format == "toml" {
				deleteMcpFromTOML(spec.path, srv.Name)
			} else {
				deleteMcpFromJSON(spec.path, srv.Name)
			}
		}
	}

	// Write to each primary target present in targetSet.
	for _, spec := range primaryMcpWriteTargets() {
		if !targetSet[spec.target] {
			continue
		}
		if spec.format == "toml" {
			if err := saveMcpToTOML(spec.path, srv); err != nil {
				return err
			}
		} else {
			if err := saveMcpToJSON(spec.path, srv); err != nil {
				return err
			}
		}
	}
	return nil
}

func deleteMcpServerFromAll(name string) {
	for _, spec := range mcpTargetSpecs() {
		if spec.format == "toml" {
			deleteMcpFromTOML(spec.path, name)
		} else {
			deleteMcpFromJSON(spec.path, name)
		}
	}
	reg := loadMcpRegistry()
	if _, ok := reg[name]; ok {
		delete(reg, name)
		saveMcpRegistry(reg)
	}
}

func findMcpByName(name string) (McpServerDTO, bool) {
	for _, it := range listAllMcpServers() {
		if it.Name == name {
			return it, true
		}
	}
	return McpServerDTO{}, false
}

func (b *Backend) handleMcp(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{"ok": true, "items": listAllMcpServers()})
		return
	}
	var req struct {
		Action    string            `json:"action"` // save | delete | toggle | toggle-target
		Name      string            `json:"name"`
		Transport string            `json:"transport"`
		Command   string            `json:"command"`
		Args      []string          `json:"args"`
		URL       string            `json:"url"`
		Env       map[string]string `json:"env"`
		Targets   []string          `json:"targets"`
		Target    string            `json:"target"`
		Enabled   *bool             `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		http.Error(w, "Tên MCP server không được để trống", http.StatusBadRequest)
		return
	}

	switch req.Action {
	case "toggle":
		srv, ok := findMcpByName(name)
		if !ok {
			http.Error(w, "Không tìm thấy MCP server: "+name, http.StatusNotFound)
			return
		}
		wantEnabled := !srv.Enabled
		if req.Enabled != nil {
			wantEnabled = *req.Enabled
		}
		reg := loadMcpRegistry()
		if !wantEnabled {
			saved := srv
			if len(srv.Targets) > 0 {
				saved.LastTargets = append([]string(nil), srv.Targets...)
			} else if len(saved.LastTargets) == 0 {
				saved.LastTargets = []string{"antigravity", "antigravity-cli", "codex"}
			}
			saved.Targets = []string{}
			saved.Enabled = false
			reg[name] = saved
			saveMcpRegistry(reg)
			if err := applyMcpTargets(srv, nil); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			b.appendAppLog("INFO", "Đã tắt MCP server: "+name)
			writeJSON(w, map[string]any{"ok": true, "items": listAllMcpServers(), "message": "Đã tắt MCP " + name})
			return
		}
		restoreTargets := srv.LastTargets
		if len(restoreTargets) == 0 {
			restoreTargets = []string{"antigravity", "antigravity-cli", "codex"}
		}
		if err := applyMcpTargets(srv, restoreTargets); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		srv.Targets = restoreTargets
		srv.LastTargets = restoreTargets
		srv.Enabled = true
		reg[name] = srv
		saveMcpRegistry(reg)
		b.appendAppLog("INFO", "Đã bật MCP server: "+name+" ("+strings.Join(restoreTargets, ", ")+")")
		writeJSON(w, map[string]any{"ok": true, "items": listAllMcpServers(), "message": "Đã bật MCP " + name})
		return

	case "toggle-target":
		target := strings.TrimSpace(req.Target)
		if target == "" {
			http.Error(w, "Thiếu tên nền tảng target", http.StatusBadRequest)
			return
		}
		srv, ok := findMcpByName(name)
		if !ok {
			http.Error(w, "Không tìm thấy MCP server: "+name, http.StatusNotFound)
			return
		}
		nextTargets := make([]string, 0, len(srv.Targets)+1)
		had := false
		for _, t := range srv.Targets {
			if t == target {
				had = true
				continue
			}
			nextTargets = append(nextTargets, t)
		}
		if !had {
			nextTargets = append(nextTargets, target)
		}
		reg := loadMcpRegistry()
		saved := srv
		if len(nextTargets) > 0 {
			saved.LastTargets = append([]string(nil), nextTargets...)
		} else if len(srv.Targets) > 0 {
			saved.LastTargets = append([]string(nil), srv.Targets...)
		}
		saved.Targets = nextTargets
		saved.Enabled = len(nextTargets) > 0
		reg[name] = saved
		saveMcpRegistry(reg)

		if err := applyMcpTargets(srv, nextTargets); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		stateText := "bật"
		if had {
			stateText = "tắt"
		}
		b.appendAppLog("INFO", fmt.Sprintf("Đã %s MCP %s trên %s", stateText, name, target))
		writeJSON(w, map[string]any{
			"ok":      true,
			"items":   listAllMcpServers(),
			"message": fmt.Sprintf("Đã %s %s trên %s", stateText, name, target),
		})
		return

	case "delete":
		deleteMcpServerFromAll(name)
		b.appendAppLog("INFO", "Đã xóa MCP server: "+name)
		writeJSON(w, map[string]any{"ok": true, "items": listAllMcpServers(), "message": "Đã xóa MCP server " + name})
		return

	default:
		targets := req.Targets
		if len(targets) == 0 {
			targets = []string{"antigravity", "antigravity-cli", "codex"}
		}
		srv := McpServerDTO{
			Name:        name,
			Transport:   req.Transport,
			Command:     req.Command,
			Args:        req.Args,
			URL:         req.URL,
			Env:         req.Env,
			Targets:     targets,
			LastTargets: targets,
			Enabled:     true,
		}
		if err := applyMcpTargets(srv, targets); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		reg := loadMcpRegistry()
		reg[name] = srv
		saveMcpRegistry(reg)
		b.appendAppLog("INFO", "Đã lưu MCP server: "+name)
		writeJSON(w, map[string]any{"ok": true, "items": listAllMcpServers(), "message": "Đã lưu MCP server " + name})
	}
}

// --- Application Log Viewer ---

func (b *Backend) appendAppLog(level, msg string) {
	logsDir := storage.ResolveLogsDir()
	_ = os.MkdirAll(logsDir, 0o755)
	f, err := os.OpenFile(filepath.Join(logsDir, "switchacc.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	line := fmt.Sprintf("[%s] [%s] %s\n", time.Now().Local().Format("2006-01-02 15:04:05"), level, msg)
	_, _ = f.WriteString(line)
}

func (b *Backend) handleLogs(w http.ResponseWriter, r *http.Request) {
	logsDir := storage.ResolveLogsDir()
	_ = os.MkdirAll(logsDir, 0o755)
	mainLog := filepath.Join(logsDir, "switchacc.log")
	if _, err := os.Stat(mainLog); os.IsNotExist(err) {
		b.appendAppLog("INFO", "Khởi động switchacc WebView2 UI")
	}

	entries, _ := os.ReadDir(logsDir)
	files := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	selected := strings.TrimSpace(r.URL.Query().Get("file"))
	if selected == "" || strings.Contains(selected, "..") || strings.ContainsAny(selected, `/\`) {
		selected = "switchacc.log"
		if len(files) > 0 {
			foundMain := false
			for _, f := range files {
				if f == "switchacc.log" {
					foundMain = true
					break
				}
			}
			if !foundMain {
				selected = files[0]
			}
		}
	}

	limit := 200
	if rawLim := r.URL.Query().Get("limit"); rawLim != "" {
		if n, err := strconv.Atoi(rawLim); err == nil && n >= 20 && n <= 5000 {
			limit = n
		}
	}

	fullPath, _ := filepath.Abs(filepath.Join(logsDir, selected))
	raw, _ := os.ReadFile(fullPath)
	allLines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if len(allLines) > 0 && allLines[len(allLines)-1] == "" {
		allLines = allLines[:len(allLines)-1]
	}
	if len(allLines) > limit {
		allLines = allLines[len(allLines)-limit:]
	}

	modAt := "-"
	if st, err := os.Stat(fullPath); err == nil {
		modAt = st.ModTime().Local().Format("02/01/2006 15:04:05")
	}

	writeJSON(w, map[string]any{
		"ok":         true,
		"fileName":   selected,
		"filePath":   fullPath,
		"modifiedAt": modAt,
		"files":      files,
		"content":    strings.Join(allLines, "\n"),
		"lineCount":  len(allLines),
	})
}

func (b *Backend) handleOpenLogsDir(w http.ResponseWriter, _ *http.Request) {
	logsDir := storage.ResolveLogsDir()
	_ = os.MkdirAll(logsDir, 0o755)
	absDir, _ := filepath.Abs(logsDir)
	if runtime.GOOS == "windows" {
		_ = exec.Command("explorer.exe", absDir).Start()
	}
	writeJSON(w, map[string]any{"ok": true})
}
