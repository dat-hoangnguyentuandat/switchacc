package reloader

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchacc/internal/engines/codex/model"
	"switchacc/internal/platform/credentialio"
)

func (r *sessionReloader) PrepareSwitch(ctx context.Context, targetEmail string) (model.PreparedTarget, error) {
	if ctx != nil && ctx.Err() != nil {
		return model.PreparedTarget{}, &model.SwitchError{
			Scope: "system",
			Code:  "cancelled",
			Stage: "preparing",
			Cause: ctx.Err(),
		}
	}
	norm := strings.ToLower(strings.TrimSpace(targetEmail))
	if norm == "" {
		return model.PreparedTarget{}, &model.SwitchError{
			Scope: "target",
			Code:  "empty_email",
			Stage: "preparing",
		}
	}
	if r.store == nil {
		return model.PreparedTarget{}, &model.SwitchError{
			Scope: "system",
			Code:  "store_missing",
			Stage: "preparing",
			Cause: errors.New("missing credential store"),
		}
	}

	r.gate.Lock()
	defer r.gate.Unlock()

	if err := r.gate.Check(""); err != nil {
		code := "coordinator"
		if errors.Is(err, model.ErrRecoveryRequired) {
			code = "recovery_required"
		}
		return model.PreparedTarget{}, &model.SwitchError{
			Scope:       "system",
			Code:        code,
			Stage:       "preparing",
			TargetEmail: norm,
			Cause:       err,
		}
	}

	if r.journalDir != "" {
		if entries, err := os.ReadDir(r.journalDir); err == nil {
			for _, de := range entries {
				if !de.IsDir() && strings.HasSuffix(de.Name(), ".json") {
					return model.PreparedTarget{}, &model.SwitchError{
						Scope:       "system",
						Code:        "recovery_required",
						Stage:       "preparing",
						TargetEmail: norm,
						Cause:       model.ErrRecoveryRequired,
					}
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return model.PreparedTarget{}, &model.SwitchError{
				Scope:       "system",
				Code:        "journal_read",
				Stage:       "preparing",
				TargetEmail: norm,
				Cause:       err,
			}
		}
	}

	acc, err := r.store.GetAccount(norm)
	if err != nil {
		return model.PreparedTarget{}, &model.SwitchError{
			Scope:       "target",
			Code:        "target_read",
			Stage:       "preparing",
			TargetEmail: norm,
			Cause:       err,
		}
	}
	authEmail, accID, err := model.ValidateAuth(acc.AuthData)
	if err != nil || !strings.EqualFold(authEmail, norm) {
		return model.PreparedTarget{}, &model.SwitchError{
			Scope:       "target",
			Code:        "invalid_credential",
			Stage:       "preparing",
			TargetEmail: norm,
			Cause:       err,
		}
	}

	st, err := r.probe(ctx)
	if err != nil {
		return model.PreparedTarget{}, &model.SwitchError{
			Scope:       "system",
			Code:        "desktop_probe",
			Stage:       "preparing",
			TargetEmail: norm,
			Cause:       err,
		}
	}

	gen := acc.Generation
	if gen == "" {
		gen = model.CredentialGeneration(acc.AuthData)
	}
	fp := hashBytes(acc.AuthData)

	noop := false
	if b, ok, err := r.readBinding(); err == nil && ok {
		if strings.EqualFold(b.Email, norm) && b.AccountID == accID && b.Generation == gen && matchesFile(st.AuthPath, fp) {
			noop = true
		}
	}

	return model.PreparedTarget{
		Email:          norm,
		AccountID:      accID,
		Revision:       acc.Revision,
		Generation:     gen,
		Fingerprint:    fp,
		Noop:           noop,
		DesktopRunning: st.Running,
	}, nil
}

func (r *sessionReloader) SwitchCredentials(ctx context.Context, target model.PreparedTarget, snapshot model.SessionSnapshot) (model.CredentialSwitchResult, error) {
	if ctx != nil && ctx.Err() != nil {
		return model.CredentialSwitchResult{}, &model.SwitchError{
			Scope:       "system",
			Code:        "cancelled",
			Stage:       "preparing",
			TargetEmail: target.Email,
			Cause:       ctx.Err(),
		}
	}
	return r.switchCredentials(ctx, target, snapshot)
}

func (r *sessionReloader) switchCredentials(ctx context.Context, target model.PreparedTarget, snapshot model.SessionSnapshot) (model.CredentialSwitchResult, error) {
	wrapErr := func(scope, code, stage string, err error) error {
		var se *model.SwitchError
		if errors.As(err, &se) {
			return se
		}
		return &model.SwitchError{
			Scope:       scope,
			Code:        code,
			Stage:       stage,
			TargetEmail: target.Email,
			Cause:       err,
		}
	}

	norm := strings.ToLower(strings.TrimSpace(target.Email))
	if norm == "" {
		return model.CredentialSwitchResult{}, wrapErr("target", "empty_email", "preparing", errors.New("target email is empty"))
	}

	r.gate.Lock()
	defer r.gate.Unlock()

	if err := r.gate.Check(""); err != nil {
		return model.CredentialSwitchResult{}, wrapErr("system", "coordinator", "preparing", err)
	}

	acc, err := r.store.GetAccount(norm)
	if err != nil {
		return model.CredentialSwitchResult{}, wrapErr("target", "target_read", "preparing", err)
	}
	if hashBytes(acc.AuthData) != target.Fingerprint {
		return model.CredentialSwitchResult{}, wrapErr("target", "target_changed", "ValidateTarget", errors.New("external credential change detected"))
	}
	authEmail, accID, err := model.ValidateAuth(acc.AuthData)
	if err != nil || !strings.EqualFold(authEmail, norm) {
		return model.CredentialSwitchResult{}, wrapErr("target", "invalid_credential", "ValidateTarget", err)
	}

	st, err := r.probe(ctx)
	if err != nil {
		return model.CredentialSwitchResult{}, wrapErr("system", "desktop_probe", "preparing", err)
	}

	if target.Noop && matchesFile(st.AuthPath, target.Fingerprint) {
		return model.CredentialSwitchResult{Noop: true}, nil
	}

	if r.journalDir != "" {
		_ = credentialio.PrivateDir(r.journalDir)
	}
	if r.backupDir != "" {
		_ = credentialio.PrivateDir(r.backupDir)
	}

	var idBuf [8]byte
	_, _ = rand.Read(idBuf[:])
	opID := hex.EncodeToString(idBuf[:])

	entry := &JournalEntry{
		OperationID:       opID,
		Stage:             StagePrepared,
		AuthPath:          st.AuthPath,
		TargetEmail:       norm,
		TargetAccountID:   accID,
		TargetGeneration:  target.Generation,
		TargetRevision:    acc.Revision,
		TargetFingerprint: target.Fingerprint,
		PriorAppRunning:   st.Running,
		PriorProcessKey:   st.ProcessKey,
		Snapshot:          snapshot,
		CreatedAt:         r.nowFunc().UTC(),
		UpdatedAt:         r.nowFunc().UTC(),
	}
	if b, ok, err := r.readBinding(); err == nil && ok {
		entry.PriorActiveEmail = b.Email
		entry.PriorAccountID = b.AccountID
		entry.PriorGeneration = b.Generation
	}
	if err := r.saveJournal(entry); err != nil {
		return model.CredentialSwitchResult{}, wrapErr("system", "credential_switch_failed", "Prepared", err)
	}

	// Stage 1: Stop Desktop if running
	if st.Running && st.PID > 0 && r.desktop != nil {
		r.stage(entry, StageStopDesktop)
		stopCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := r.desktop.Stop(stopCtx, st.PID)
		cancel()
		if err != nil {
			r.abort(ctx, entry)
			return model.CredentialSwitchResult{}, wrapErr("system", "credential_switch_failed", "StopDesktop", err)
		}
		if err := r.quiescent(ctx, st.AuthPath); err != nil {
			r.abort(ctx, entry)
			return model.CredentialSwitchResult{}, wrapErr("system", "credential_switch_failed", "StopDesktop", err)
		}
	}

	// Stage 2: Capture final A credential backup
	r.stage(entry, StageCaptureFinalA)
	if priorRaw, err := credentialio.Read(st.AuthPath); err == nil {
		entry.PriorHadAuth = true
		entry.PriorFingerprint = hashBytes(priorRaw)
		if r.backupDir != "" {
			backupName := opID + "_a.json"
			backupPath := filepath.Join(r.backupDir, backupName)
			if wErr := credentialio.Write(backupPath, priorRaw); wErr == nil {
				entry.PriorAuthBackup = backupName
			}
		}
		if priorEmail, priorAccID, valErr := model.ValidateAuth(priorRaw); valErr == nil {
			pNorm := strings.ToLower(strings.TrimSpace(priorEmail))
			entry.PriorActiveEmail = pNorm
			entry.PriorAccountID = priorAccID
			entry.PriorGeneration = model.CredentialGeneration(priorRaw)
			_ = r.store.MergeActiveCredential(pNorm, &model.CodexAccountEnvelope{
				Email:      pNorm,
				AuthData:   json.RawMessage(priorRaw),
				Generation: entry.PriorGeneration,
			})
		}
		_ = r.saveJournal(entry)
	} else if !errors.Is(err, os.ErrNotExist) {
		r.abort(ctx, entry)
		return model.CredentialSwitchResult{}, wrapErr("system", "capture_final_auth", "CaptureFinalA", err)
	}

	// Stage 3: Install target credential
	r.stage(entry, StageInstallTarget)
	if err := credentialio.Write(st.AuthPath, acc.AuthData); err != nil {
		_ = r.rollback(ctx, entry)
		return model.CredentialSwitchResult{}, wrapErr("system", "credential_switch_failed", "InstallTarget", err)
	}
	if !matchesFile(st.AuthPath, target.Fingerprint) {
		_ = r.rollback(ctx, entry)
		return model.CredentialSwitchResult{}, wrapErr("system", "credential_switch_failed", "InstallTarget", errors.New("installed credential verification failed"))
	}
	_ = r.writeBinding(Binding{
		Email:      norm,
		AccountID:  accID,
		Generation: target.Generation,
		AuthPath:   st.AuthPath,
	})

	// Stage 4: Start Desktop if it was running
	var restartInfo model.RestartInfo
	if st.Running && r.desktop != nil {
		r.stage(entry, StageStartDesktop)
		startCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		var startErr error
		if len(snapshot.Targets) > 0 && snapshot.Targets[0].ThreadID != "" {
			restartInfo, startErr = r.desktop.StartWithThread(startCtx, snapshot.Targets[0].ThreadID)
		} else {
			restartInfo, startErr = r.desktop.Start(startCtx)
		}
		cancel()
		if startErr != nil {
			_ = r.rollback(ctx, entry)
			return model.CredentialSwitchResult{}, wrapErr("system", "credential_switch_failed", "StartDesktop", startErr)
		}
	}

	// Stage 5: Commit
	r.stage(entry, StageCommit)
	r.cleanup(entry)

	return model.CredentialSwitchResult{
		Noop:                false,
		CredentialInstalled: true,
		Restart:             restartInfo,
	}, nil
}
