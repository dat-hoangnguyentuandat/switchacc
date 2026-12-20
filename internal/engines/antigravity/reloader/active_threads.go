package reloader

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

// ActiveThread describes an active Antigravity conversation thread discovered from local SQLite databases.
type ActiveThread struct {
	ThreadID   string `json:"thread_id"`
	Project    string `json:"project"`
	IsMainPane bool   `json:"is_main_pane"`
	Model      string `json:"model,omitempty"`
	ModelSlug  string `json:"model_slug,omitempty"`
	ModelLabel string `json:"model_label,omitempty"`
}

// EffectiveModelID returns the best non-empty model identifier for this thread.
func (t ActiveThread) EffectiveModelID() string {
	if s := strings.TrimSpace(t.Model); s != "" {
		return s
	}
	if s := strings.TrimSpace(t.ModelSlug); s != "" {
		return s
	}
	return strings.TrimSpace(t.ModelLabel)
}

type threadCandidate struct {
	threadID       string
	dbMtime        time.Time
	walMtime       time.Time
	hasDb          bool
	hasWal         bool
	effectiveMtime time.Time
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func cleanFileURI(uri string) string {
	s := strings.TrimSpace(uri)
	s = strings.TrimPrefix(s, "file:///")
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, "%20", " ")
	s = strings.ReplaceAll(s, "%3A", ":")
	s = strings.ReplaceAll(s, "%3a", ":")
	return filepath.Clean(s)
}

func parseWorkspaceProject(workspaceURIs string) string {
	trimmed := strings.TrimSpace(workspaceURIs)
	if trimmed == "" {
		return ""
	}
	for _, part := range strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '"' || r == '[' || r == ']'
	}) {
		cleaned := cleanFileURI(part)
		if cleaned != "" && cleaned != "." {
			return filepath.Base(cleaned)
		}
	}
	return ""
}

func parseSQLiteTimestamp(raw any) (time.Time, bool) {
	switch v := raw.(type) {
	case time.Time:
		return v, !v.IsZero()
	case int64:
		if v > 1e12 {
			return time.UnixMilli(v).UTC(), true
		}
		if v > 0 {
			return time.Unix(v, 0).UTC(), true
		}
	case float64:
		if v > 1e12 {
			return time.UnixMilli(int64(v)).UTC(), true
		}
		if v > 0 {
			return time.Unix(int64(v), 0).UTC(), true
		}
	case string:
		s := strings.TrimSpace(v)
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true
			}
		}
	case []byte:
		return parseSQLiteTimestamp(string(v))
	}
	return time.Time{}, false
}

func isValidModelEnumToken(tok string) bool {
	if len(tok) < 4 || len(tok) > 96 {
		return false
	}
	for _, r := range tok {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.' && r != '/' {
			return false
		}
	}
	return true
}

func extractModelEnumFromGenMetadata(blob []byte) string {
	s := string(blob)
	for _, prefix := range []string{"MODEL_", "claude-", "gemini-"} {
		idx := strings.Index(s, prefix)
		if idx < 0 {
			continue
		}
		end := idx
		for end < len(s) && (s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z' || s[end] >= '0' && s[end] <= '9' || s[end] == '_' || s[end] == '-' || s[end] == '.') {
			end++
		}
		cand := s[idx:end]
		if isValidModelEnumToken(cand) {
			return cand
		}
	}
	return ""
}

// ExtractConversationModelEnum reads the most recent generator metadata model enum from a conversation SQLite DB.
func ExtractConversationModelEnum(dbPath string) string {
	if !isFile(dbPath) {
		return ""
	}
	dsn := "file:" + filepath.ToSlash(dbPath) + "?mode=ro&_pragma=busy_timeout(1500)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return ""
	}
	defer db.Close()

	rows, err := db.Query(`SELECT metadata FROM steps ORDER BY rowid DESC LIMIT 20`)
	if err != nil {
		return ""
	}
	defer rows.Close()

	for rows.Next() {
		var blob []byte
		if err := rows.Scan(&blob); err != nil || len(blob) == 0 {
			continue
		}
		if modelID := extractModelEnumFromGenMetadata(blob); modelID != "" {
			return modelID
		}
	}
	return ""
}

func queryConversationSummaryMeta(db *sql.DB, threadID string) (project string, killed bool, mtime time.Time, found bool) {
	if db == nil || strings.TrimSpace(threadID) == "" {
		return "", false, time.Time{}, false
	}
	var workspaces sql.NullString
	var killedRaw any
	var modRaw any
	err := db.QueryRow(
		`SELECT workspace_uris, killed, last_modified_time FROM conversation_summaries WHERE conversation_id = ? LIMIT 1`,
		threadID,
	).Scan(&workspaces, &killedRaw, &modRaw)
	if err != nil {
		return "", false, time.Time{}, false
	}
	project = parseWorkspaceProject(workspaces.String)
	switch kv := killedRaw.(type) {
	case int64:
		killed = kv != 0
	case bool:
		killed = kv
	case string:
		killed = strings.EqualFold(strings.TrimSpace(kv), "true") || strings.TrimSpace(kv) == "1"
	}
	if t, ok := parseSQLiteTimestamp(modRaw); ok {
		mtime = t
	}
	return project, killed, mtime, true
}

// ScanActiveConversations scans conversationsDir and summariesDbPath for recently active conversation threads.
func ScanActiveConversations(conversationsDir, summariesDbPath string, activeWindow time.Duration) ([]ActiveThread, error) {
	if strings.TrimSpace(conversationsDir) == "" {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			conversationsDir = filepath.Join(home, ".gemini", "antigravity", "conversations")
		}
	}
	if strings.TrimSpace(summariesDbPath) == "" {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			summariesDbPath = filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
		}
	}
	if activeWindow <= 0 {
		activeWindow = 2 * time.Hour
	}

	entries, err := os.ReadDir(conversationsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	cands := make(map[string]*threadCandidate)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		var threadID string
		var isWal bool
		switch {
		case strings.HasSuffix(name, ".db-wal"):
			threadID = strings.TrimSuffix(name, ".db-wal")
			isWal = true
		case strings.HasSuffix(name, ".db"):
			threadID = strings.TrimSuffix(name, ".db")
		default:
			continue
		}
		if strings.TrimSpace(threadID) == "" {
			continue
		}
		info, ierr := entry.Info()
		if ierr != nil {
			continue
		}
		c, ok := cands[threadID]
		if !ok {
			c = &threadCandidate{threadID: threadID}
			cands[threadID] = c
		}
		if isWal {
			c.hasWal = true
			c.walMtime = info.ModTime()
		} else {
			c.hasDb = true
			c.dbMtime = info.ModTime()
		}
		if info.ModTime().After(c.effectiveMtime) {
			c.effectiveMtime = info.ModTime()
		}
	}

	var sumDB *sql.DB
	if isFile(summariesDbPath) {
		dsn := "file:" + filepath.ToSlash(summariesDbPath) + "?mode=ro&_pragma=busy_timeout(1500)"
		if db, oerr := sql.Open("sqlite", dsn); oerr == nil {
			sumDB = db
			defer sumDB.Close()
		}
	}

	cutoff := time.Now().Add(-activeWindow)
	list := make([]*threadCandidate, 0, len(cands))
	for _, c := range cands {
		if !c.hasDb || c.effectiveMtime.Before(cutoff) {
			continue
		}
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].effectiveMtime.After(list[j].effectiveMtime)
	})

	out := make([]ActiveThread, 0, len(list))
	for i, c := range list {
		project, killed, _, found := queryConversationSummaryMeta(sumDB, c.threadID)
		if found && killed {
			continue
		}
		dbPath := filepath.Join(conversationsDir, c.threadID+".db")
		modelEnum := ExtractConversationModelEnum(dbPath)
		out = append(out, ActiveThread{
			ThreadID:   c.threadID,
			Project:    project,
			IsMainPane: i == 0,
			Model:      modelEnum,
		})
	}
	return out, nil
}
