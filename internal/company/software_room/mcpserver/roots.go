// Reconstructed from ceo-kit.exe (.text 0x1401e6480..0x1401e7300)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"switchacc/internal/company/software_room/aicontext"
)

const rootsRequestTimeout = 3 * time.Second

func parseFileURIForOS(rawURI, goos string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false
	}
	host := u.Host
	if host != "" && !strings.EqualFold(host, "localhost") {
		if goos != "windows" {
			return "", false
		}
		p := strings.ReplaceAll(path.Clean(u.Path), "/", `\`)
		return `\\` + host + p, true
	}

	p := u.Path
	if strings.IndexRune(p, 0) >= 0 {
		return "", false
	}
	if goos == "windows" {
		if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		cleaned := path.Clean(strings.ReplaceAll(p, `\`, "/"))
		return strings.ReplaceAll(cleaned, "/", `\`), true
	}
	if p == "" {
		return "", false
	}
	return path.Clean(p), true
}

func (s *Server) requestRoots() {
	s.mu.Lock()
	if !s.clientSupportsRoots {
		s.rootsReason = "workspace_unresolved"
		s.mu.Unlock()
		return
	}
	s.rootsSeq++
	reqID := fmt.Sprintf("ceo-kit/roots/%d", s.rootsSeq)
	s.pendingRootsID = reqID
	s.pendingRootsExpiry = time.Now().Add(rootsRequestTimeout)
	s.mu.Unlock()

	pkt := map[string]any{
		"jsonrpc": "2.0",
		"id":      reqID,
		"method":  "roots/list",
	}
	s.writeMu.Lock()
	_ = writePacket(s.out, pkt)
	s.writeMu.Unlock()
}

func (s *Server) expireRootsRequest() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingRootsID != "" && time.Now().After(s.pendingRootsExpiry) {
		s.pendingRootsID = ""
		if s.workspaceRoot == "" {
			s.rootsReason = "workspace_roots_timeout"
		}
	}
}

func (s *Server) handleRootsMessage(line []byte) bool {
	s.expireRootsRequest()

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		return false
	}
	if _, hasMethod := raw["method"]; hasMethod {
		return false
	}
	_, hasResult := raw["result"]
	_, hasError := raw["error"]
	if !hasResult && !hasError {
		return false
	}

	var idStr string
	if rawID, ok := raw["id"]; ok {
		_ = json.Unmarshal(rawID, &idStr)
	}
	var jsonrpcVer string
	if rawVer, ok := raw["jsonrpc"]; ok {
		_ = json.Unmarshal(rawVer, &jsonrpcVer)
	}
	if jsonrpcVer != "2.0" {
		return false
	}

	s.mu.Lock()
	expectedID := s.pendingRootsID
	if expectedID == "" || idStr != expectedID {
		s.mu.Unlock()
		return false
	}
	s.pendingRootsID = ""
	s.mu.Unlock()

	if hasError {
		s.mu.Lock()
		s.rootsReason = "workspace_unresolved"
		s.mu.Unlock()
		return true
	}

	var payload struct {
		Roots []struct {
			URI  string `json:"uri"`
			Name string `json:"name"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(raw["result"], &payload); err != nil {
		s.mu.Lock()
		s.rootsReason = "invalid_roots_response"
		s.mu.Unlock()
		return true
	}

	resolvedRoots := make(map[string]string)
	for _, r := range payload.Roots {
		localPath, ok := parseFileURIForOS(r.URI, "windows")
		if !ok {
			s.mu.Lock()
			s.rootsReason = "invalid_workspace_uri"
			s.mu.Unlock()
			return true
		}
		ws, reason := aicontext.ResolveWorkspace(localPath)
		if reason != "" {
			s.mu.Lock()
			s.rootsReason = reason
			s.mu.Unlock()
			return true
		}
		resolvedRoots[strings.ToLower(ws)] = ws
	}

	if len(resolvedRoots) == 0 {
		s.mu.Lock()
		s.rootsReason = "workspace_unresolved"
		s.mu.Unlock()
		return true
	}
	if len(resolvedRoots) > 1 {
		s.mu.Lock()
		s.workspaceRoot = ""
		s.rootsReason = "workspace_ambiguous"
		s.mu.Unlock()
		return true
	}

	var onlyRoot string
	for _, ws := range resolvedRoots {
		onlyRoot = ws
	}
	s.mu.Lock()
	s.workspaceRoot = onlyRoot
	s.rootsReason = ""
	s.mu.Unlock()

	if s.catalog != nil {
		res := aicontext.SyncWorkspace(context.Background(), onlyRoot, s.catalog)
		res.Warn(s.errOut)
	}
	return true
}
