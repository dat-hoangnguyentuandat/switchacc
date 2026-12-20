package reloader

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/connector"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
	"switchacc/internal/platform/credentialio"
)

type SwitchStage string

const (
	StagePrepared      SwitchStage = "Prepared"
	StageStopDesktop   SwitchStage = "StopDesktop"
	StageCaptureFinalA SwitchStage = "CaptureFinalA"
	StageValidate      SwitchStage = "ValidateTarget"
	StageInstallTarget SwitchStage = "InstallTarget"
	StageStartDesktop  SwitchStage = "StartDesktop"
	StageCommit        SwitchStage = "Commit"
	StageRolledBack    SwitchStage = "RolledBack"
)

type Binding struct {
	Email      string `json:"email"`
	AccountID  string `json:"account_id"`
	Generation string `json:"generation"`
	AuthPath   string `json:"auth_path"`
}

type DesktopState struct {
	Running          bool
	PID              int
	ProcessKey       string
	AuthPath         string
	Backend          string
	LauncherVerified bool
	BusyKnown        bool
	Busy             bool
	WritersSafe      bool
	Email            string
	AccountID        string
	Ready            bool
}

type JournalEntry struct {
	OperationID       string                `json:"operation_id"`
	Stage             SwitchStage           `json:"stage"`
	AuthPath          string                `json:"auth_path"`
	TargetEmail       string                `json:"target_email"`
	TargetAccountID   string                `json:"target_account_id"`
	TargetGeneration  string                `json:"target_generation"`
	TargetRevision    uint64                `json:"target_revision"`
	TargetFingerprint string                `json:"target_fingerprint"`
	PriorActiveEmail  string                `json:"prior_active_email"`
	PriorAccountID    string                `json:"prior_account_id"`
	PriorGeneration   string                `json:"prior_generation"`
	PriorHadAuth      bool                  `json:"prior_had_auth"`
	PriorAuthBackup   string                `json:"prior_auth_backup"`
	PriorFingerprint  string                `json:"prior_fingerprint"`
	PriorAppRunning   bool                  `json:"prior_app_running"`
	PriorProcessKey   string                `json:"prior_process_key"`
	Snapshot          model.SessionSnapshot `json:"session_snapshot"`
	AffectedChats     []ipc.ChatTurnRef     `json:"affected_chats,omitempty"`
	CaptureWarnings   []string              `json:"capture_warnings,omitempty"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
}

type BrokerAwareDesktop interface {
	SetBrokerClient(c *broker.Client)
}

type DesktopLifecycle interface {
	IsRunning(ctx context.Context) (bool, int, error)
	OpenThread(ctx context.Context, threadID string) error
	Start(ctx context.Context) (model.RestartInfo, error)
	StartWithThread(ctx context.Context, threadID string) (model.RestartInfo, error)
	Stop(ctx context.Context, pid int) error
	VerifyIdentity(ctx context.Context, pid int, expectedEmail string) (bool, error)
}

type VerifiedDesktop interface {
	DesktopLifecycle
	Probe(ctx context.Context) (DesktopState, error)
	Quiescent(ctx context.Context, authPath string) error
	WaitPipeReady(ctx context.Context, pid int, timeout time.Duration) error
}

type SessionReloader interface {
	GetActiveSessionEmail() (string, error)
	PrepareSwitch(ctx context.Context, targetEmail string) (model.PreparedTarget, error)
	Reconcile() error
	RecoverPendingJournals() error
	SwitchCredentials(ctx context.Context, target model.PreparedTarget, snapshot model.SessionSnapshot) (model.CredentialSwitchResult, error)
}

type sessionReloader struct {
	store          store.AccountStore
	desktop        DesktopLifecycle
	gate           *model.Coordinator
	activeAuthPath string
	journalDir     string
	backupDir      string
	bindingPath    string
	nowFunc        func() time.Time
	refresher      connector.TokenRefresher
}

func NewSessionReloader(st store.AccountStore, activeAuthPath string, desktop DesktopLifecycle, gate *model.Coordinator) SessionReloader {
	ap := strings.TrimSpace(activeAuthPath)
	if ap == "" {
		ap = ResolveDefaultCodexAuthPath()
	}
	if desktop == nil {
		desktop = NewWindowsChatGPTLifecycle(ap)
	}
	if gate == nil {
		gate = &model.Coordinator{}
	}
	var baseDir string
	if st != nil {
		baseDir = filepath.Join(st.GetStoreDir(), ".runtime")
	} else if ap != "" {
		baseDir = filepath.Join(filepath.Dir(ap), ".runtime")
	}
	return &sessionReloader{
		store:          st,
		desktop:        desktop,
		gate:           gate,
		activeAuthPath: ap,
		journalDir:     filepath.Join(baseDir, "journal"),
		backupDir:      filepath.Join(baseDir, "backups"),
		bindingPath:    filepath.Join(baseDir, "binding.json"),
		nowFunc:        time.Now,
		refresher: connector.NewTokenRefresherWithOptions(
			connector.DefaultOpenAITokenEndpoint,
			connector.DefaultOpenAIClientID,
			nil,
			time.Now,
		),
	}
}

func (r *sessionReloader) probe(ctx context.Context) (DesktopState, error) {
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var st DesktopState
	if vd, ok := r.desktop.(VerifiedDesktop); ok {
		var err error
		st, err = vd.Probe(pCtx)
		if err != nil {
			return DesktopState{}, err
		}
	} else if r.desktop != nil {
		running, pid, err := r.desktop.IsRunning(pCtx)
		if err != nil {
			return DesktopState{}, err
		}
		st = DesktopState{
			Running:  running,
			PID:      pid,
			AuthPath: r.activeAuthPath,
		}
	}
	if st.AuthPath == "" {
		st.AuthPath = r.activeAuthPath
	}
	if st.AuthPath != "" && filepath.IsAbs(st.AuthPath) {
		st.AuthPath = filepath.Clean(st.AuthPath)
		if err := credentialio.CheckPath(st.AuthPath); err != nil {
			return DesktopState{}, err
		}
	}
	return st, nil
}

func (r *sessionReloader) GetActiveSessionEmail() (string, error) {
	st, err := r.probe(context.Background())
	if err == nil && strings.TrimSpace(st.Email) != "" {
		return strings.ToLower(strings.TrimSpace(st.Email)), nil
	}
	authPath := r.activeAuthPath
	if st.AuthPath != "" {
		authPath = st.AuthPath
	}
	if authPath != "" {
		raw, rErr := credentialio.Read(authPath)
		if rErr == nil {
			if email, _, valErr := model.ValidateAuth(raw); valErr == nil {
				return strings.ToLower(strings.TrimSpace(email)), nil
			}
		} else if !errors.Is(rErr, os.ErrNotExist) {
			return "", rErr
		}
	}
	if b, ok, err := r.readBinding(); err == nil && ok && strings.TrimSpace(b.Email) != "" {
		return strings.ToLower(strings.TrimSpace(b.Email)), nil
	}
	return "", nil
}

func (r *sessionReloader) readBinding() (Binding, bool, error) {
	if r.bindingPath == "" {
		return Binding{}, false, nil
	}
	raw, err := credentialio.Read(r.bindingPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Binding{}, false, nil
		}
		return Binding{}, false, err
	}
	var b Binding
	if err := json.Unmarshal(raw, &b); err != nil {
		return Binding{}, false, err
	}
	return b, true, nil
}

func (r *sessionReloader) writeBinding(b Binding) error {
	if r.bindingPath == "" {
		return nil
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return credentialio.Write(r.bindingPath, raw)
}

func (r *sessionReloader) Reconcile() error {
	r.gate.Lock()
	defer r.gate.Unlock()

	if r.store == nil {
		return nil
	}
	st, _ := r.probe(context.Background())
	authPath := r.activeAuthPath
	if st.AuthPath != "" {
		authPath = st.AuthPath
	}
	if authPath == "" {
		return nil
	}
	raw, err := credentialio.Read(authPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	email, accID, err := model.ValidateAuth(raw)
	if err != nil {
		return nil
	}
	norm := strings.ToLower(strings.TrimSpace(email))
	gen := model.CredentialGeneration(raw)

	_ = r.store.MergeActiveCredential(norm, &model.CodexAccountEnvelope{
		Email:      norm,
		AuthData:   json.RawMessage(raw),
		Generation: gen,
	})
	_ = r.writeBinding(Binding{
		Email:      norm,
		AccountID:  accID,
		Generation: gen,
		AuthPath:   authPath,
	})
	return nil
}

func (r *sessionReloader) quiescent(ctx context.Context, authPath string) error {
	qCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if vd, ok := r.desktop.(VerifiedDesktop); ok {
		return vd.Quiescent(qCtx, authPath)
	}
	return nil
}

func (r *sessionReloader) waitReady(ctx context.Context, pid int) error {
	wCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if vd, ok := r.desktop.(VerifiedDesktop); ok {
		return vd.WaitPipeReady(wCtx, pid, 15*time.Second)
	}
	return nil
}

func (r *sessionReloader) abort(ctx context.Context, entry *JournalEntry) {
	if entry == nil {
		return
	}
	if entry.PriorAppRunning && r.desktop != nil {
		sCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if info, err := r.desktop.Start(sCtx); err == nil && info.PID > 0 {
			_ = r.waitReady(sCtx, info.PID)
		}
		cancel()
	}
	r.stage(entry, StageRolledBack)
	r.cleanup(entry)
}

func (r *sessionReloader) rollback(ctx context.Context, entry *JournalEntry) error {
	if entry == nil {
		return nil
	}
	qCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if r.desktop != nil {
		if running, pid, err := r.desktop.IsRunning(qCtx); err == nil && running && pid > 0 {
			_ = r.desktop.Stop(qCtx, pid)
		}
	}
	_ = r.quiescent(qCtx, entry.AuthPath)

	if entry.PriorHadAuth && entry.PriorAuthBackup != "" {
		backupPath := entry.PriorAuthBackup
		if !filepath.IsAbs(backupPath) {
			backupPath = filepath.Join(r.backupDir, backupPath)
		}
		if raw, err := credentialio.Read(backupPath); err == nil {
			if err := credentialio.Write(entry.AuthPath, raw); err != nil {
				return err
			}
			if email, accID, err := model.ValidateAuth(raw); err == nil {
				_ = r.writeBinding(Binding{
					Email:      strings.ToLower(strings.TrimSpace(email)),
					AccountID:  accID,
					Generation: model.CredentialGeneration(raw),
					AuthPath:   entry.AuthPath,
				})
			}
		}
	} else if !entry.PriorHadAuth && entry.AuthPath != "" {
		if matchesFile(entry.AuthPath, entry.TargetFingerprint) {
			_ = os.Remove(entry.AuthPath)
		}
	}

	r.abort(ctx, entry)
	return nil
}

func (r *sessionReloader) RecoverPendingJournals() error {
	r.gate.Lock()
	defer r.gate.Unlock()

	if r.journalDir == "" {
		return nil
	}
	entries, err := os.ReadDir(r.journalDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	ctx := context.Background()
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") {
			continue
		}
		jPath := filepath.Join(r.journalDir, de.Name())
		raw, err := credentialio.Read(jPath)
		if err != nil {
			continue
		}
		var entry JournalEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			_ = os.Remove(jPath)
			continue
		}
		if entry.Stage == StageCommit || entry.Stage == StageRolledBack {
			r.cleanup(&entry)
			continue
		}
		if matchesFile(entry.AuthPath, entry.TargetFingerprint) {
			_ = r.writeBinding(Binding{
				Email:      entry.TargetEmail,
				AccountID:  entry.TargetAccountID,
				Generation: entry.TargetGeneration,
				AuthPath:   entry.AuthPath,
			})
			r.stage(&entry, StageCommit)
			r.cleanup(&entry)
			continue
		}
		if err := r.rollback(ctx, &entry); err != nil {
			r.gate.RecoveryRequired = true
			return err
		}
	}
	r.gate.RecoveryRequired = false
	return nil
}

func (r *sessionReloader) saveJournal(entry *JournalEntry) error {
	if r.journalDir == "" || entry == nil {
		return nil
	}
	entry.UpdatedAt = r.nowFunc().UTC()
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return credentialio.Write(filepath.Join(r.journalDir, entry.OperationID+".json"), raw)
}

func (r *sessionReloader) stage(entry *JournalEntry, st SwitchStage) {
	if entry == nil {
		return
	}
	entry.Stage = st
	_ = r.saveJournal(entry)
}

func (r *sessionReloader) cleanup(entry *JournalEntry) {
	if entry == nil {
		return
	}
	if r.journalDir != "" && entry.OperationID != "" {
		_ = os.Remove(filepath.Join(r.journalDir, entry.OperationID+".json"))
	}
	if entry.PriorAuthBackup != "" {
		bp := entry.PriorAuthBackup
		if !filepath.IsAbs(bp) && r.backupDir != "" {
			bp = filepath.Join(r.backupDir, bp)
		}
		_ = os.Remove(bp)
	}
	if r.backupDir != "" && entry.OperationID != "" {
		_ = os.Remove(filepath.Join(r.backupDir, entry.OperationID+"_b.json"))
	}
}

func matchesFile(path, expectedHash string) bool {
	if path == "" || expectedHash == "" {
		return false
	}
	raw, err := credentialio.Read(path)
	if err != nil {
		return false
	}
	return hashBytes(raw) == expectedHash
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum)
}

func codexHomeFromAuthPath(authPath string) string {
	trimmed := strings.TrimSpace(authPath)
	if trimmed == "" {
		return ""
	}
	return broker.NormalizeCodexHome(filepath.Dir(trimmed))
}

func updateActiveSessionPID(ls broker.LaunchSession, pid int) {
	if strings.TrimSpace(ls.MetaPath) == "" || pid <= 0 {
		return
	}
	meta := ls.Meta
	meta.DesktopPID = pid
	_ = broker.WriteActiveSession(ls.MetaPath, meta)
}

func probeBrokerEmailBestEffort(ctx context.Context, client *broker.Client) string {
	if client == nil {
		return ""
	}
	pCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	res, err := client.AccountRead(pCtx)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(res.Email))
}

func mergeEnvOverrides(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return base
	}
	upperOverrides := make(map[string]struct{}, len(overrides))
	for k := range overrides {
		upperOverrides[strings.ToUpper(k)] = struct{}{}
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		idx := strings.IndexByte(entry, '=')
		if idx > 0 {
			if _, replaced := upperOverrides[strings.ToUpper(entry[:idx])]; replaced {
				continue
			}
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}
