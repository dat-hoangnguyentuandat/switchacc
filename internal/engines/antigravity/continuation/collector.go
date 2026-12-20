package continuation

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type threadCandidate struct {
	threadID       string
	dbMtime        time.Time
	walMtime       time.Time
	hasDb          bool
	hasWal         bool
	effectiveMtime time.Time
}

type summaryMeta struct {
	exists           bool
	parentID         string
	workspaceURIs    string
	killed           bool
	lastModifiedTime time.Time
	hasModTime       bool
	status           string
	notFullyIdle     bool
	hasRuntimeState  bool
}

type ancestorEntry struct {
	threadID string
	meta     summaryMeta
}

type parentCandidate struct {
	thread    ActiveThread
	topoDepth int
}

type childCandidate struct {
	thread         ActiveThread
	effectiveMtime time.Time
	topoDepth      int
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func resolveUserHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(home)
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

func parseSQLiteBool(v any) bool {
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

func querySummaryMeta(db *sql.DB, threadID string) summaryMeta {
	if db == nil || strings.TrimSpace(threadID) == "" {
		return summaryMeta{}
	}
	var ws sql.NullString
	var killedRaw any
	var modRaw any
	var parentID sql.NullString
	err := db.QueryRow(
		`SELECT workspace_uris, killed, last_modified_time, COALESCE(parent_conversation_id, '') FROM conversation_summaries WHERE conversation_id = ? LIMIT 1`,
		threadID,
	).Scan(&ws, &killedRaw, &modRaw, &parentID)
	if err != nil {
		// Fallback without parent_conversation_id column
		err = db.QueryRow(
			`SELECT workspace_uris, killed, last_modified_time FROM conversation_summaries WHERE conversation_id = ? LIMIT 1`,
			threadID,
		).Scan(&ws, &killedRaw, &modRaw)
		if err != nil {
			return summaryMeta{}
		}
	}
	t, hasMod := parseSQLiteTimestamp(modRaw)
	return summaryMeta{
		exists:           true,
		parentID:         strings.TrimSpace(parentID.String),
		workspaceURIs:    ws.String,
		killed:           parseSQLiteBool(killedRaw),
		lastModifiedTime: t,
		hasModTime:       hasMod,
	}
}

func collectAncestorChain(db *sql.DB, threadID string, cache map[string]summaryMeta) []ancestorEntry {
	var chain []ancestorEntry
	seen := make(map[string]struct{})
	cur := threadID
	for depth := 0; depth < 10 && cur != ""; depth++ {
		if _, dup := seen[cur]; dup {
			break
		}
		seen[cur] = struct{}{}
		meta, ok := cache[cur]
		if !ok {
			meta = querySummaryMeta(db, cur)
			cache[cur] = meta
		}
		chain = append(chain, ancestorEntry{threadID: cur, meta: meta})
		cur = meta.parentID
	}
	return chain
}

// ScanContinuationTargets scans local conversation databases to identify threads needing continuation after a switch.
func ScanContinuationTargets(req CaptureRequest) ([]ActiveThread, error) {
	convDir := strings.TrimSpace(req.ConversationsDir)
	sumPath := strings.TrimSpace(req.SummariesDbPath)
	if home := resolveUserHomeDir(); home != "" {
		if convDir == "" {
			convDir = filepath.Join(home, ".gemini", "antigravity", "conversations")
		}
		if sumPath == "" {
			sumPath = filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
		}
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}

	entries, err := os.ReadDir(convDir)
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
		var tid string
		var isWal bool
		switch {
		case strings.HasSuffix(name, ".db-wal"):
			tid = strings.TrimSuffix(name, ".db-wal")
			isWal = true
		case strings.HasSuffix(name, ".db"):
			tid = strings.TrimSuffix(name, ".db")
		default:
			continue
		}
		if strings.TrimSpace(tid) == "" {
			continue
		}
		info, ierr := entry.Info()
		if ierr != nil {
			continue
		}
		c, ok := cands[tid]
		if !ok {
			c = &threadCandidate{threadID: tid}
			cands[tid] = c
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
	if isFile(sumPath) {
		dsn := "file:" + filepath.ToSlash(sumPath) + "?mode=ro&_pragma=busy_timeout(1500)"
		if db, oerr := sql.Open("sqlite", dsn); oerr == nil {
			sumDB = db
			defer sumDB.Close()
		}
	}

	hintSet := make(map[string]struct{}, len(req.InterruptedHints))
	for _, h := range req.InterruptedHints {
		if t := strings.TrimSpace(h); t != "" {
			hintSet[t] = struct{}{}
		}
	}

	cutoff := now.Add(-30 * time.Minute)
	if !req.NotBefore.IsZero() && req.NotBefore.After(cutoff) {
		cutoff = req.NotBefore
	}

	metaCache := make(map[string]summaryMeta)
	var parents []parentCandidate
	var children []childCandidate

	for _, c := range cands {
		if !c.hasDb {
			continue
		}
		_, isHinted := hintSet[c.threadID]
		if !isHinted && c.effectiveMtime.Before(cutoff) {
			continue
		}
		chain := collectAncestorChain(sumDB, c.threadID, metaCache)
		var meta summaryMeta
		if len(chain) > 0 {
			meta = chain[0].meta
		}
		if meta.exists && meta.killed && !isHinted {
			continue
		}
		dbPath := filepath.Join(convDir, c.threadID+".db")
		modelID, slug, label := ExtractConversationModelMetadata(dbPath)
		reason := "recent_activity"
		if isHinted {
			reason = "interrupted_hint"
		}
		th := ActiveThread{
			ThreadID:   c.threadID,
			Project:    parseWorkspaceProject(meta.workspaceURIs),
			Model:      modelID,
			ModelSlug:  slug,
			ModelLabel: label,
			Reason:     reason,
		}
		if len(chain) <= 1 {
			parents = append(parents, parentCandidate{thread: th, topoDepth: 0})
		} else {
			children = append(children, childCandidate{thread: th, effectiveMtime: c.effectiveMtime, topoDepth: len(chain) - 1})
		}
	}

	sort.Slice(children, func(i, j int) bool {
		return children[i].effectiveMtime.After(children[j].effectiveMtime)
	})

	out := make([]ActiveThread, 0, len(parents)+len(children))
	for i, p := range parents {
		th := p.thread
		th.IsMainPane = i == 0
		out = append(out, th)
	}
	for _, ch := range children {
		out = append(out, ch.thread)
	}
	return out, nil
}
