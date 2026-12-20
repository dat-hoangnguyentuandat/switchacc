package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"switchacc/internal/platform/proc"
)

const (
	languageServerServicePrefix = "/exa.language_server_pb.LanguageServerService"
	discoveryCacheTTL           = 5 * time.Second
)

var (
	ErrLanguageServerNotFound = errors.New("antigravity language server not found")

	csrfTokenRe = regexp.MustCompile(`--csrf_token(?:=|\s+)(?:["']?)([a-zA-Z0-9_-]+)(?:["']?)`)

	discoveryCacheMu   sync.RWMutex
	cachedServerInfo   *ServerInfo
	cachedServerInfoAt time.Time
)

// ServerInfo identifies a discovered local Antigravity language server instance.
type ServerInfo struct {
	PID       int    `json:"pid"`
	CSRFToken string `json:"csrf_token"`
	Port      int    `json:"port"`
	LSVersion string `json:"ls_version,omitempty"`
}

// BaseURL returns the loopback HTTP base URL for the language server.
func (s *ServerInfo) BaseURL() string {
	if s == nil || s.Port <= 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", s.Port)
}

// ProcessCandidate represents a candidate language server OS process.
type ProcessCandidate struct {
	PID         int    `json:"ProcessId"`
	CommandLine string `json:"CommandLine"`
}

// DaemonHubInfo represents a hub_<pid>.json file written by the Antigravity daemon.
type DaemonHubInfo struct {
	PID       int    `json:"pid"`
	HTTPSPort int    `json:"httpsPort,omitempty"`
	HTTPPort  int    `json:"httpPort"`
	LSVersion string `json:"lsVersion,omitempty"`
	CSRFToken string `json:"csrfToken"`
}

// ExtractCSRFToken extracts the --csrf_token argument from a process command line.
func ExtractCSRFToken(cmdLine string) string {
	m := csrfTokenRe.FindStringSubmatch(cmdLine)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// QueryLanguageServerProcesses finds running Antigravity language_server processes.
func QueryLanguageServerProcesses() ([]ProcessCandidate, error) {
	procs, err := proc.FindProcesses("language_server")
	if err != nil {
		return nil, fmt.Errorf("failed querying processes: %w", err)
	}
	out := make([]ProcessCandidate, 0, len(procs))
	for _, p := range procs {
		lowerName := strings.ToLower(p.ExeName)
		lowerCmd := strings.ToLower(p.CommandLine)
		if !strings.Contains(lowerName, "language_server") && !strings.Contains(lowerCmd, "language_server") {
			continue
		}
		if !strings.Contains(lowerCmd, "antigravity") && !strings.Contains(lowerCmd, "csrf_token") {
			continue
		}
		out = append(out, ProcessCandidate{
			PID:         p.PID,
			CommandLine: p.CommandLine,
		})
	}
	return out, nil
}

// DiscoverListeningPorts returns loopback TCP listening ports owned by pid.
func DiscoverListeningPorts(pid int) ([]int, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("invalid PID %d", pid)
	}
	return proc.DiscoverLoopbackPorts(pid)
}

func probeHTTPPortContext(ctx context.Context, port int, csrfToken string) bool {
	if port <= 0 {
		return false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	url := fmt.Sprintf("http://127.0.0.1:%d%s/GetAuthStatus", port, languageServerServicePrefix)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, strings.NewReader("{}"))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if csrfToken != "" {
		req.Header.Set("X-Csrf-Token", csrfToken)
		req.Header.Set("x-codeium-csrf-token", csrfToken)
	}
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 500
}

func discoverListeningPortContext(ctx context.Context, pid int, csrfToken string) (int, error) {
	ports, err := DiscoverListeningPorts(pid)
	if err != nil {
		return 0, err
	}
	for _, port := range ports {
		if probeHTTPPortContext(ctx, port, csrfToken) {
			return port, nil
		}
	}
	return 0, ErrLanguageServerNotFound
}

// CheckServerLiveness verifies whether info's language server is alive and responding.
func CheckServerLiveness(ctx context.Context, info *ServerInfo) bool {
	if info == nil || info.PID <= 0 || info.Port <= 0 {
		return false
	}
	if !proc.IsAlive(info.PID) {
		return false
	}
	return probeHTTPPortContext(ctx, info.Port, info.CSRFToken)
}

// InvalidateDiscoveryCache clears the cached language server discovery entry.
func InvalidateDiscoveryCache() {
	discoveryCacheMu.Lock()
	defer discoveryCacheMu.Unlock()
	cachedServerInfo = nil
	cachedServerInfoAt = time.Time{}
}

// GetCachedServerInfo returns a cached ServerInfo if still fresh and alive.
func GetCachedServerInfo() *ServerInfo {
	discoveryCacheMu.RLock()
	info := cachedServerInfo
	ts := cachedServerInfoAt
	discoveryCacheMu.RUnlock()
	if info == nil || time.Since(ts) > discoveryCacheTTL {
		return nil
	}
	if !proc.IsAlive(info.PID) {
		InvalidateDiscoveryCache()
		return nil
	}
	cp := *info
	return &cp
}

func setCachedServerInfo(info *ServerInfo) {
	if info == nil {
		return
	}
	cp := *info
	discoveryCacheMu.Lock()
	cachedServerInfo = &cp
	cachedServerInfoAt = time.Now()
	discoveryCacheMu.Unlock()
}

// DefaultDaemonDiscoveryDir returns the Antigravity daemon discovery directory (~/.gemini/antigravity/daemon).
func DefaultDaemonDiscoveryDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity", "daemon")
}

func parseDaemonHubFile(path string) (*DaemonHubInfo, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var hub DaemonHubInfo
	if err := json.Unmarshal(raw, &hub); err != nil {
		return nil, err
	}
	if hub.PID <= 0 {
		base := filepath.Base(path)
		if strings.HasPrefix(base, "hub_") && strings.HasSuffix(base, ".json") {
			if pid, perr := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(base, "hub_"), ".json")); perr == nil {
				hub.PID = pid
			}
		}
	}
	return &hub, nil
}

// ReadLatestDaemonHubLSVersion returns the newest LSVersion found in daemon hub_*.json files.
func ReadLatestDaemonHubLSVersion() string {
	dir := DefaultDaemonDiscoveryDir()
	if dir == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	type candidate struct {
		path  string
		mtime time.Time
	}
	var files []candidate
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "hub_") || !strings.HasSuffix(name, ".json") {
			continue
		}
		info, ierr := entry.Info()
		if ierr != nil {
			continue
		}
		files = append(files, candidate{path: filepath.Join(dir, name), mtime: info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].mtime.After(files[j].mtime)
	})
	for _, f := range files {
		hub, herr := parseDaemonHubFile(f.path)
		if herr == nil && strings.TrimSpace(hub.LSVersion) != "" {
			return strings.TrimSpace(hub.LSVersion)
		}
	}
	return ""
}

// ResolveDaemonHubInfo looks up a live DaemonHubInfo matching pid (or newest alive if pid == 0).
func ResolveDaemonHubInfo(pid int) (*DaemonHubInfo, error) {
	dir := DefaultDaemonDiscoveryDir()
	if dir == "" {
		return nil, ErrLanguageServerNotFound
	}
	if pid > 0 {
		hubPath := filepath.Join(dir, fmt.Sprintf("hub_%d.json", pid))
		hub, err := parseDaemonHubFile(hubPath)
		if err == nil && hub != nil && hub.HTTPPort > 0 && proc.IsAlive(pid) {
			return hub, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type item struct {
		hub   *DaemonHubInfo
		mtime time.Time
	}
	var items []item
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "hub_") || !strings.HasSuffix(name, ".json") {
			continue
		}
		hub, herr := parseDaemonHubFile(filepath.Join(dir, name))
		if herr != nil || hub == nil || hub.PID <= 0 || hub.HTTPPort <= 0 {
			continue
		}
		if pid > 0 && hub.PID != pid {
			continue
		}
		if !proc.IsAlive(hub.PID) {
			continue
		}
		info, _ := entry.Info()
		var mt time.Time
		if info != nil {
			mt = info.ModTime()
		}
		items = append(items, item{hub: hub, mtime: mt})
	}
	if len(items) == 0 {
		return nil, ErrLanguageServerNotFound
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].mtime.After(items[j].mtime)
	})
	return items[0].hub, nil
}

// CleanupDaemonHubFilesForPIDs removes stale hub_<pid>.json files for the specified PIDs.
func CleanupDaemonHubFilesForPIDs(pids []int) {
	dir := DefaultDaemonDiscoveryDir()
	if dir == "" {
		return
	}
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		_ = os.Remove(filepath.Join(dir, fmt.Sprintf("hub_%d.json", pid)))
	}
}

// DiscoverLanguageServer discovers a live Antigravity language server using a background context.
func DiscoverLanguageServer() (*ServerInfo, error) {
	return DiscoverLanguageServerContext(context.Background())
}

// DiscoverLanguageServerContext discovers a live Antigravity language server via daemon hub files or process/port probing.
func DiscoverLanguageServerContext(ctx context.Context) (*ServerInfo, error) {
	if cached := GetCachedServerInfo(); cached != nil {
		if probeHTTPPortContext(ctx, cached.Port, cached.CSRFToken) {
			return cached, nil
		}
		InvalidateDiscoveryCache()
	}

	// 1. Fast path: daemon hub file
	if hub, err := ResolveDaemonHubInfo(0); err == nil && hub != nil && hub.HTTPPort > 0 {
		if probeHTTPPortContext(ctx, hub.HTTPPort, hub.CSRFToken) {
			info := &ServerInfo{
				PID:       hub.PID,
				CSRFToken: hub.CSRFToken,
				Port:      hub.HTTPPort,
				LSVersion: hub.LSVersion,
			}
			setCachedServerInfo(info)
			return info, nil
		}
	}

	// 2. Fallback: enumerate language_server processes and probe loopback ports
	candidates, err := QueryLanguageServerProcesses()
	if err != nil {
		return nil, err
	}
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		csrf := ExtractCSRFToken(cand.CommandLine)
		if hub, herr := ResolveDaemonHubInfo(cand.PID); herr == nil && hub != nil {
			if csrf == "" {
				csrf = hub.CSRFToken
			}
			if hub.HTTPPort > 0 && probeHTTPPortContext(ctx, hub.HTTPPort, csrf) {
				info := &ServerInfo{
					PID:       cand.PID,
					CSRFToken: csrf,
					Port:      hub.HTTPPort,
					LSVersion: hub.LSVersion,
				}
				setCachedServerInfo(info)
				return info, nil
			}
		}
		port, perr := discoverListeningPortContext(ctx, cand.PID, csrf)
		if perr == nil && port > 0 {
			info := &ServerInfo{
				PID:       cand.PID,
				CSRFToken: csrf,
				Port:      port,
				LSVersion: ReadLatestDaemonHubLSVersion(),
			}
			setCachedServerInfo(info)
			return info, nil
		}
	}
	return nil, ErrLanguageServerNotFound
}
