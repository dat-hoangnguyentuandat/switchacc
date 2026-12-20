package manager

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/codex/connector"
	"switchacc/internal/platform/credentialio"
)

const (
	maxDiagDetailLen   = 512
	maxDiagLogFileSize = 2 << 20 // 2 MiB
)

var oauthDiagLogMu sync.Mutex

type candidateProbeRecord struct {
	Source string `json:"source"`
	Path   string `json:"path,omitempty"`
	Stage  string `json:"stage,omitempty"`
	Result string `json:"result"`
	Stderr string `json:"stderr,omitempty"`
}

type oauthDiagEntry struct {
	TS              string                 `json:"ts"`
	AttemptID       string                 `json:"attempt_id"`
	Mode            string                 `json:"mode"`
	Stage           string                 `json:"stage"`
	Code            string                 `json:"code"`
	CandidatesTried []candidateProbeRecord `json:"candidates_tried,omitempty"`
	MSIXAttempted   bool                   `json:"msix_attempted"`
	MSIXResult      string                 `json:"msix_result,omitempty"`
	Detail          string                 `json:"detail,omitempty"`
}

func truncateDiagDetail(s string) string {
	clean := connector.SanitizeDiagnosticText(s)
	if len(clean) <= maxDiagDetailLen {
		return clean
	}
	return clean[:maxDiagDetailLen]
}

func extractClientStderr(client connector.OAuthClient) string {
	if client == nil {
		return ""
	}
	if sp, ok := client.(connector.StderrProvider); ok {
		return truncateDiagDetail(sp.LastStderrSummary())
	}
	return ""
}

func summarizeCandidateProbes(probes []candidateProbeRecord, msixAttempted bool, msixResult string) string {
	parts := make([]string, 0, len(probes)+1)
	for _, p := range probes {
		parts = append(parts, fmt.Sprintf("%s:%s", p.Source, p.Result))
	}
	if msixAttempted && strings.TrimSpace(msixResult) != "" {
		parts = append(parts, "msix:"+strings.TrimSpace(msixResult))
	}
	return truncateDiagDetail(strings.Join(parts, "; "))
}

func appendOAuthDiagLog(logPath string, entry oauthDiagEntry) {
	p := strings.TrimSpace(logPath)
	if p == "" {
		return
	}
	if entry.TS == "" {
		entry.TS = time.Now().UTC().Format(time.RFC3339)
	}
	entry.Detail = truncateDiagDetail(entry.Detail)
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	raw = append(raw, '\n')

	oauthDiagLogMu.Lock()
	defer oauthDiagLogMu.Unlock()

	if err := credentialio.CheckPath(p); err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	if info, err := os.Stat(p); err == nil && info.Size() >= maxDiagLogFileSize {
		backup := p + ".1"
		_ = os.Remove(backup)
		_ = os.Rename(p, backup)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(raw)
	_ = f.Close()
}
