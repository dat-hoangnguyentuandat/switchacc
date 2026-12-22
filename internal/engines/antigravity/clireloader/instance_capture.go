package clireloader

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"switchacc/internal/platform/proc"
)

type logEntry struct {
	path  string
	mtime time.Time
}

type parsedSession struct {
	proc            proc.ProcessInfo
	explicitConvID  string
	hasContinueFlag bool
	preservedFlags  []string
}

type cliSummaryRecord struct {
	conversationID   string
	workspaceProject string
	killed           bool
	lastModifiedTime time.Time
	hasModTime       bool
}

var uuidRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func parseWorkspaceURI(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "file:///")
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, "%20", " ")
	s = strings.ReplaceAll(s, "%3A", ":")
	s = strings.ReplaceAll(s, "%3a", ":")
	return filepath.Clean(s)
}

func toBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true") || strings.TrimSpace(x) == "1"
	}
	return false
}

func parseTimestampAny(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, !x.IsZero()
	case int64:
		if x > 1e12 {
			return time.UnixMilli(x).UTC(), true
		}
		if x > 0 {
			return time.Unix(x, 0).UTC(), true
		}
	case float64:
		if x > 1e12 {
			return time.UnixMilli(int64(x)).UTC(), true
		}
		if x > 0 {
			return time.Unix(int64(x), 0).UTC(), true
		}
	case string:
		s := strings.TrimSpace(x)
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true
			}
		}
	case []byte:
		return parseTimestampAny(string(x))
	}
	return time.Time{}, false
}

func normalizeDirKey(dir string) string {
	return strings.ToLower(strings.TrimRight(filepath.Clean(strings.TrimSpace(dir)), `\/`))
}

func sameWorkspaceDir(a, b string) bool {
	ka := normalizeDirKey(a)
	kb := normalizeDirKey(b)
	return ka != "" && ka == kb
}

func loadCLISummaryRecords(summariesDbPath string) []cliSummaryRecord {
	if _, err := os.Stat(summariesDbPath); err != nil {
		return nil
	}
	dsn := "file:" + filepath.ToSlash(summariesDbPath) + "?mode=ro&_pragma=busy_timeout(1500)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil
	}
	defer db.Close()

	rows, err := db.Query(`SELECT conversation_id, workspace_uris, killed, last_modified_time FROM conversation_summaries`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []cliSummaryRecord
	for rows.Next() {
		var cid string
		var ws sql.NullString
		var killedRaw any
		var modRaw any
		if err := rows.Scan(&cid, &ws, &killedRaw, &modRaw); err != nil {
			continue
		}
		t, ok := parseTimestampAny(modRaw)
		out = append(out, cliSummaryRecord{
			conversationID:   strings.TrimSpace(cid),
			workspaceProject: parseWorkspaceURI(ws.String),
			killed:           toBool(killedRaw),
			lastModifiedTime: t,
			hasModTime:       ok,
		})
	}
	return out
}

func inspectPIDLogFile(dataDir string, pid int) string {
	if pid <= 0 {
		return ""
	}
	pidMarker := regexp.MustCompile(fmt.Sprintf("Starting language server process with pid %d([^0-9]|$)", pid))
	logsDir := filepath.Join(dataDir, "logs")
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		return ""
	}
	var list []logEntry
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, ierr := entry.Info()
		if ierr != nil {
			continue
		}
		list = append(list, logEntry{
			path:  filepath.Join(logsDir, entry.Name()),
			mtime: info.ModTime(),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].mtime.After(list[j].mtime)
	})
	for _, le := range list {
		raw, rerr := os.ReadFile(le.path)
		if rerr != nil {
			continue
		}
		if !pidMarker.Match(raw) {
			continue
		}
		matches := uuidRe.FindAllString(string(raw), -1)
		if len(matches) > 0 {
			return matches[len(matches)-1]
		}
	}
	return ""
}

// CaptureInstances snapshots all running Antigravity CLI instances along with their working directories and conversation IDs.
func (r *Reloader) CaptureInstances() ([]CLIInstance, error) {
	allProcs, err := r.listProcesses()
	if err != nil {
		return nil, err
	}
	var sessions []parsedSession
	for _, p := range allProcs {
		if !isAgyProcess(p) {
			continue
		}
		cid, hasCont, flags := ParseCLICommandLine(p.CommandLine)
		sessions = append(sessions, parsedSession{
			proc:            p,
			explicitConvID:  cid,
			hasContinueFlag: hasCont,
			preservedFlags:  flags,
		})
	}
	if len(sessions) == 0 {
		return nil, nil
	}

	dataDir := r.cliDataDir()
	summaries := loadCLISummaryRecords(filepath.Join(dataDir, "conversation_summaries.db"))
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].lastModifiedTime.After(summaries[j].lastModifiedTime)
	})

	binPath := r.resolveBinaryPath()
	instances := make([]CLIInstance, 0, len(sessions))
	for _, s := range sessions {
		wd := r.readWorkingDir(s.proc.PID)
		if wd == "" {
			wd = extractProjectFlagValue(s.preservedFlags)
		}
		termKind, parentShell := ClassifyParentTerminal(s.proc, allProcs)
		convID := s.explicitConvID
		if convID == "" && wd != "" {
			for _, rec := range summaries {
				if !rec.killed && sameWorkspaceDir(rec.workspaceProject, wd) {
					convID = rec.conversationID
					break
				}
			}
		}
		if convID == "" {
			convID = inspectPIDLogFile(dataDir, s.proc.PID)
		}
		instances = append(instances, CLIInstance{
			PID:            s.proc.PID,
			StartNano:      s.proc.StartNano,
			ParentShellPID: parentShell,
			TerminalKind:   termKind,
			BinaryPath:     binPath,
			WorkingDir:     wd,
			PreservedFlags: s.preservedFlags,
			ConversationID: convID,
		})
	}
	return instances, nil
}
