package ipc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"switchacc/internal/engines/codex/model"
)

func DefaultCodexSqlitePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get user home dir: %w", err)
	}
	return filepath.Join(home, ".codex", "thread_history_1.sqlite"), nil
}

func openSessionDB(ctx context.Context, dbPath string) (*sql.DB, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, err
	}
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	slashed := filepath.ToSlash(absPath)
	if vol := filepath.VolumeName(absPath); vol != "" && !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "query_only(1)")
	u := &url.URL{
		Scheme:   "file",
		Path:     slashed,
		RawQuery: q.Encode(),
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open sqlite ro: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func ReadSessionCandidates(ctx context.Context, catalogDBPath, historyDBPath string) ([]model.SessionCandidate, error) {
	catDB, err := openSessionDB(ctx, catalogDBPath)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	defer catDB.Close()

	histDB, err := openSessionDB(ctx, historyDBPath)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	defer histDB.Close()

	rows, err := catDB.QueryContext(ctx, "SELECT id FROM threads WHERE archived = 0 ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	var threadIDs []string
	allowed := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("catalog: %w", err)
		}
		threadIDs = append(threadIDs, id)
		allowed[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("catalog: %w", err)
	}
	_ = rows.Close()

	byThread := make(map[string]*model.SessionCandidate, len(threadIDs))
	for _, id := range threadIDs {
		byThread[id] = &model.SessionCandidate{ThreadID: id}
	}

	turnRows, err := histDB.QueryContext(ctx, `
		SELECT thread_id, turn_id, status, COALESCE(error_json,''), COALESCE(started_at,0), COALESCE(completed_at,0)
		FROM turns
		ORDER BY thread_id, COALESCE(completed_at, started_at, 0) ASC, rowid ASC
	`)
	if err == nil {
		for turnRows.Next() {
			var threadID, turnID, status, errJSON string
			var startedAt, completedAt int64
			if err := turnRows.Scan(&threadID, &turnID, &status, &errJSON, &startedAt, &completedAt); err != nil {
				continue
			}
			cand, ok := byThread[threadID]
			if !ok {
				continue
			}
			cand.LatestTurnID = turnID
			cand.LatestTurnStatus = status
			if strings.TrimSpace(errJSON) != "" && json.Valid([]byte(errJSON)) {
				cand.LatestError = json.RawMessage(errJSON)
			} else {
				cand.LatestError = nil
			}
			ts := completedAt
			if startedAt > ts {
				ts = startedAt
			}
			if ts > cand.LastEventAtMS {
				cand.LastEventAtMS = ts
				cand.ActivityBasis = "turn_event"
			}
		}
		_ = turnRows.Close()
	}

	itemRows, err := histDB.QueryContext(ctx, `
		SELECT thread_id, COALESCE(created_at_ms,0), COALESCE(started_at_ms,0), COALESCE(completed_at_ms,0)
		FROM turn_items
	`)
	if err == nil {
		for itemRows.Next() {
			var threadID string
			var createdAt, startedAt, completedAt int64
			if err := itemRows.Scan(&threadID, &createdAt, &startedAt, &completedAt); err != nil {
				continue
			}
			cand, ok := byThread[threadID]
			if !ok {
				continue
			}
			ts := createdAt
			if startedAt > ts {
				ts = startedAt
			}
			if completedAt > ts {
				ts = completedAt
			}
			if ts > cand.LastEventAtMS {
				cand.LastEventAtMS = ts
				cand.ActivityBasis = "item_event"
			}
		}
		_ = itemRows.Close()
	}

	out := make([]model.SessionCandidate, 0, len(threadIDs))
	for _, id := range threadIDs {
		out = append(out, *byThread[id])
	}
	return out, nil
}

func ScanTelemetryBlockingTurns(ctx context.Context, sqlitePath string) ([]IncompleteTurn, error) {
	return scanTurns(ctx, sqlitePath)
}

func scanTurns(ctx context.Context, sqlitePath string) ([]IncompleteTurn, error) {
	path := strings.TrimSpace(sqlitePath)
	if path == "" {
		var err error
		path, err = DefaultCodexSqlitePath()
		if err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_journal_mode=WAL&_busy_timeout=5000", filepath.ToSlash(path))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite ro: %w", err)
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON;"); err != nil {
		return nil, fmt.Errorf("pragma query_only: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT thread_id, turn_id, status, COALESCE(error_json, ''), COALESCE(started_at, 0), COALESCE(completed_at, 0)
		FROM turns
		WHERE rowid IN (SELECT MAX(rowid) FROM turns GROUP BY thread_id)
	`)
	if err != nil {
		return nil, fmt.Errorf("query latest turns: %w", err)
	}
	defer rows.Close()

	var result []IncompleteTurn
	for rows.Next() {
		var t IncompleteTurn
		if err := rows.Scan(&t.ThreadID, &t.TurnID, &t.Status, &t.ErrorJSON, &t.StartedAt, &t.CompletedAt); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
