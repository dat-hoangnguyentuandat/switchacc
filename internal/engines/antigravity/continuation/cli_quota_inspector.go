package continuation

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"switchacc/internal/engines/antigravity/connector"
)

// CLIQuotaFailure represents a quota or TOS error detected in a CLI conversation's latest step.
type CLIQuotaFailure struct {
	ThreadID       string
	Project        string
	Model          string
	ModelSlug      string
	ModelLabel     string
	StepIdx        int
	ErrorText      string
	IsTOSViolation bool
	Severity       connector.AccountErrorSeverity
}

func classifyInterruptedReason(errText string) (connector.AccountErrorSeverity, bool) {
	sev := connector.ClassifyAccountErrorSeverity("", errText, "", "", 0)
	return sev, sev == connector.ErrorSeverityTOSViolation
}

func isQuotaErrorStep(errText string) bool {
	sev := connector.ClassifyAccountErrorSeverity("", errText, "", "", 0)
	return sev == connector.ErrorSeverityQuota || sev == connector.ErrorSeverityTOSViolation || sev == connector.ErrorSeverityAuth
}

func inspectLatestStep(dbPath string) (stepIdx int, errText string, ok bool) {
	if !isFile(dbPath) {
		return 0, "", false
	}
	dsn := "file:" + filepath.ToSlash(dbPath) + "?mode=ro&_pragma=busy_timeout(1500)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return 0, "", false
	}
	defer db.Close()

	var idx int
	var data []byte
	err = db.QueryRow(`SELECT rowid, data FROM steps ORDER BY rowid DESC LIMIT 1`).Scan(&idx, &data)
	if err != nil {
		return 0, "", false
	}
	return idx, extractSanitizedErrorText(data), true
}

// SnapshotMaxCLIStepIndices records the latest SQLite rowid per conversation DB in conversationsDir.
func SnapshotMaxCLIStepIndices(conversationsDir string) map[string]int {
	out := make(map[string]int)
	entries, err := os.ReadDir(conversationsDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}
		tid := strings.TrimSuffix(entry.Name(), ".db")
		idx, _, ok := inspectLatestStep(filepath.Join(conversationsDir, entry.Name()))
		if ok {
			out[tid] = idx
		}
	}
	return out
}

// InspectCLIQuotaFailures scans CLI conversation DBs for new quota or TOS failures since baselineStepIndices.
func InspectCLIQuotaFailures(conversationsDir, summariesDbPath string, baselineStepIndices map[string]int) ([]CLIQuotaFailure, error) {
	entries, err := os.ReadDir(conversationsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var sumDB *sql.DB
	if isFile(summariesDbPath) {
		dsn := "file:" + filepath.ToSlash(summariesDbPath) + "?mode=ro&_pragma=busy_timeout(1500)"
		if db, oerr := sql.Open("sqlite", dsn); oerr == nil {
			sumDB = db
			defer sumDB.Close()
		}
	}

	var failures []CLIQuotaFailure
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}
		tid := strings.TrimSuffix(entry.Name(), ".db")
		dbPath := filepath.Join(conversationsDir, entry.Name())
		stepIdx, errText, ok := inspectLatestStep(dbPath)
		if !ok || errText == "" {
			continue
		}
		if prevIdx, exists := baselineStepIndices[tid]; exists && stepIdx <= prevIdx {
			continue
		}
		if !isQuotaErrorStep(errText) {
			continue
		}
		sev, isTOS := classifyInterruptedReason(errText)
		meta := querySummaryMeta(sumDB, tid)
		modelID, slug, label := ExtractConversationModelMetadata(dbPath)
		failures = append(failures, CLIQuotaFailure{
			ThreadID:       tid,
			Project:        parseWorkspaceProject(meta.workspaceURIs),
			Model:          modelID,
			ModelSlug:      slug,
			ModelLabel:     label,
			StepIdx:        stepIdx,
			ErrorText:      errText,
			IsTOSViolation: isTOS,
			Severity:       sev,
		})
	}
	return failures, nil
}
