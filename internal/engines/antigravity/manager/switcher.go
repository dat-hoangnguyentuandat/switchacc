package manager

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"switchacc/internal/engines/antigravity/clireloader"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/engines/antigravity/wincred"
)

const defaultContinuationHistoryKeep = 20

func isDefaultServerDiscoverer(fn func() (*connector.ServerInfo, error)) bool {
	if fn == nil {
		return true
	}
	return reflect.ValueOf(fn).Pointer() == reflect.ValueOf(connector.DiscoverLanguageServer).Pointer()
}

func (m *AccountManager) discoverLanguageServer(ctx context.Context) (*connector.ServerInfo, error) {
	if m != nil && m.reloader != nil && m.reloader.ServerDiscoverer != nil && !isDefaultServerDiscoverer(m.reloader.ServerDiscoverer) {
		return m.reloader.ServerDiscoverer()
	}
	return connector.DiscoverLanguageServerContext(ctx)
}

func (m *AccountManager) isDesktopRunning(ctx context.Context) bool {
	if m.desktopRunningFn != nil {
		return m.desktopRunningFn(ctx)
	}
	pidFinder := reloader.FindAntigravityPIDs
	if m.reloader != nil && m.reloader.PIDFinder != nil {
		pidFinder = m.reloader.PIDFinder
	}
	if pids, err := pidFinder(); err == nil && len(pids) > 0 {
		return true
	}
	_, err := m.discoverLanguageServer(ctx)
	return err == nil
}

func mergeContinuationSummaries(a, b *continuation.ContinuationSummary) *continuation.ContinuationSummary {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := &continuation.ContinuationSummary{
		TotalThreads:   a.TotalThreads + b.TotalThreads,
		SuccessCount:   a.SuccessCount + b.SuccessCount,
		FailedCount:    a.FailedCount + b.FailedCount,
		SuccessThreads: append(append([]string(nil), a.SuccessThreads...), b.SuccessThreads...),
		Errors:         append(append([]string(nil), a.Errors...), b.Errors...),
	}
	return out
}

func restoreSnapshot(path string, fallback []continuation.ActiveThread) []continuation.ActiveThread {
	if path != "" {
		if snapshot, err := continuation.ReadSnapshot(path); err == nil && len(snapshot.ActiveThreads) > 0 {
			return snapshot.ActiveThreads
		}
	}
	return fallback
}

// SwitchAccount switches the active Antigravity session to targetEmail using default SwitchOptions.
func (m *AccountManager) SwitchAccount(ctx context.Context, targetEmail string) (*SwitchResult, error) {
	return m.SwitchAccountWithOptions(ctx, targetEmail, SwitchOptions{})
}

// SwitchAccountWithOptions performs a full credential swap, LS/CLI reload, and post-switch continuation.
func (m *AccountManager) SwitchAccountWithOptions(ctx context.Context, targetEmail string, opts SwitchOptions) (*SwitchResult, error) {
	start := time.Now()
	normTarget := normalizeIdentity(targetEmail)
	if normTarget == "" {
		return nil, errors.New("target email cannot be empty")
	}

	var result *SwitchResult
	err := m.session.mutate(ctx, func(mutCtx context.Context) error {
		if m.store == nil {
			return errors.New("account store is not initialized")
		}
		// Check the target before disturbing the running session.
		if target, err := m.store.GetAccount(normTarget); err != nil || !target.IsValid() {
			return fmt.Errorf("target account not found in account store: %s", normTarget)
		}
		desktopRunning := m.isDesktopRunning(mutCtx)
		if desktopRunning {
			if info, derr := m.discoverLanguageServer(mutCtx); derr == nil && info != nil {
				_ = connector.NewClient(info).AuthLogout(mutCtx)
			}
		}

		var desktopPath, cliPath string
		var capturedThreads, capturedCLIThreads []continuation.ActiveThread
		req := continuation.CaptureRequest{Now: time.Now(), InterruptedHints: opts.InterruptedHints, IsFreeAccount: opts.IsFreeAccount}
		if !opts.SkipContinuation && m.continuation != nil {
			desktopPath, capturedThreads, _ = m.continuation.CaptureSnapshot(req)
		}
		var cliInstances []clireloader.CLIInstance
		if m.cliReloader != nil {
			cliInstances, _ = m.cliReloader.CaptureInstances()
		}
		if !opts.SkipContinuation && m.cliContinuation != nil && len(cliInstances) > 0 {
			cliPath, capturedCLIThreads, _ = m.cliContinuation.CaptureSnapshot(req)
		}

		// Capture may update the target itself, so read it afterwards.
		prevEmail, _, _ := m.captureSessionInternal(mutCtx)
		targetTok, gerr := m.store.GetAccount(normTarget)
		if gerr != nil || targetTok == nil || !targetTok.IsValid() {
			return fmt.Errorf("target account not found in account store: %s", normTarget)
		}

		tokCopy := *targetTok
		if targetTok.RefreshToken != "" {
			refreshed, rerr := connector.EnsureSwitchToken(mutCtx, m.oauthRefresher, &tokCopy)
			if rerr != nil {
				if err := mutCtx.Err(); err != nil {
					return err
				}
				// The IDE can renew a stored grant independently. Never replace it with a failed response.
				LogSwitchEvent(opts.TimelineDir, "switch_refresh_failed", "Using the stored grant after refresh failed", map[string]any{
					"target_email": normTarget, "expired": !tokCopy.Expiry.After(time.Now()),
				})
			}
			if refreshed {
				if err := m.store.UpdateAccountTelemetryMetadata(normTarget, "", "", nil, targetTok, &tokCopy); err != nil {
					return fmt.Errorf("save refreshed switch target: %w", err)
				}
			}
		}

		if len(cliInstances) > 0 {
			if err := m.cliReloader.StopInstances(mutCtx, cliInstances); err != nil {
				return fmt.Errorf("stop CLI before switch: %w", err)
			}
		}
		relaunchStoppedCLI := func() {
			if len(cliInstances) > 0 {
				_ = m.cliReloader.Sleep(mutCtx, time.Second)
				if opts.SkipContinuation {
					_, _ = m.cliReloader.Relaunch(mutCtx, cliInstances)
				} else {
					_, _ = m.cliReloader.RelaunchAndContinue(mutCtx, cliInstances, opts.FallbackPrompt)
				}
			}
		}

		// The IDE reads app storage when the new credential becomes visible.
		isGcpTos := tokCopy.IsGcpTos != nil && *tokCopy.IsGcpTos
		if m.reloader != nil {
			if serr := reloader.SyncAppStorageToSWithGcp(m.reloader.StoragePath, normTarget, isGcpTos); serr != nil {
				LogSwitchEvent(opts.TimelineDir, "app_storage_sync_error", fmt.Sprintf("failed syncing app storage for %s: %v", normTarget, serr), map[string]any{
					"target_email": normTarget,
					"is_gcp_tos":   isGcpTos,
					"error":        serr.Error(),
				})
			}
		}

		writer := m.wincredWriter
		if writer == nil {
			writer = wincred.WriteToken
		}
		if werr := writer(&tokCopy); werr != nil {
			relaunchStoppedCLI()
			return fmt.Errorf("failed writing live credential for %s: %w", normTarget, werr)
		}

		result = &SwitchResult{TargetEmail: normTarget, PreviousEmail: prevEmail, CredentialSwitched: true, Duration: time.Since(start)}
		verifier := m.wincredVerifier
		if verifier == nil {
			verifier = wincred.VerifyWrittenSlotConsistency
		}
		if verr := verifier(&tokCopy); verr != nil {
			LogSwitchEvent(opts.TimelineDir, "slot_consistency_failed", fmt.Sprintf("slot consistency verification failed for %s: %v", normTarget, verr), map[string]any{
				"target_email": normTarget,
				"unified":      tokCopy.Unified,
				"error":        verr.Error(),
			})
			relaunchStoppedCLI()
			return fmt.Errorf("credential slot consistency check failed for %s: %w", normTarget, verr)
		}

		// Reload language server if desktop is running: A2 Hot-Sync -> A1 Kill LS fallback
		hotSwapped := false
		var newInfo *connector.ServerInfo
		if desktopRunning && m.reloader != nil {
			a2Succeeded := false

			// A2: Try hot-sync via GetAuthStatus on the existing LS first
			if info, derr := m.discoverLanguageServer(mutCtx); derr == nil && info != nil {
				client := connector.NewClient(info)
				if _, a2Err := m.reloader.SyncViaGetAuthStatus(mutCtx, client, normTarget); a2Err == nil {
					us, uerr := client.GetUserStatus(mutCtx)
					ramEmail := ""
					if uerr == nil && us != nil {
						ramEmail = normalizeIdentity(us.Email)
					}
					matched := uerr == nil && ramEmail == normTarget
					LogSwitchEvent(opts.TimelineDir, "RAM_CHECK_DONE", fmt.Sprintf("A2 hot-sync RAM check: expected=%s got=%s", normTarget, ramEmail), map[string]any{
						"strategy":       "A2_hot_sync",
						"expected_email": normTarget,
						"ram_email":      ramEmail,
						"matched":        matched,
					})
					if matched {
						newInfo = info
						hotSwapped = true
						a2Succeeded = true
					}
				} else {
					LogSwitchEvent(opts.TimelineDir, "a2_hotsync_fallback", fmt.Sprintf("A2 hot-sync failed for %s, falling back to A1 LS recycle: %v", normTarget, a2Err), map[string]any{
						"target_email": normTarget,
						"error":        a2Err.Error(),
					})
				}
			}

			// A1: Fall back to RecycleLanguageServer ONLY if A2 failed or RAM email mismatched
			if !a2Succeeded {
				recycledInfo, _, rerr := m.reloader.RecycleLanguageServer(mutCtx, normTarget)
				if rerr != nil {
					relaunchStoppedCLI()
					return fmt.Errorf("failed recycling language server for %s: %w", normTarget, rerr)
				}

				postInfo, derr := m.discoverLanguageServer(mutCtx)
				if derr != nil || postInfo == nil {
					postInfo = recycledInfo
				}
				if postInfo == nil {
					relaunchStoppedCLI()
					return fmt.Errorf("language server not found after recycle for %s: %w", normTarget, derr)
				}

				us, uerr := connector.NewClient(postInfo).GetUserStatus(mutCtx)
				if uerr != nil || us == nil {
					relaunchStoppedCLI()
					return fmt.Errorf("failed verifying RAM identity after recycle for %s: %w", normTarget, uerr)
				}
				ramEmail := normalizeIdentity(us.Email)
				LogSwitchEvent(opts.TimelineDir, "RAM_CHECK_DONE", fmt.Sprintf("A1 recycle RAM check: expected=%s got=%s", normTarget, ramEmail), map[string]any{
					"strategy":       "A1_recycle_ls",
					"expected_email": normTarget,
					"ram_email":      ramEmail,
					"matched":        ramEmail == normTarget,
				})
				if ramEmail != normTarget {
					relaunchStoppedCLI()
					return fmt.Errorf("identity mismatch in RAM: expected %s, got %s", normTarget, ramEmail)
				}
				newInfo = postInfo
				hotSwapped = true
			}
		}

		// Read the snapshots again after the language server has switched identities.
		capturedThreads = restoreSnapshot(desktopPath, capturedThreads)
		var contSummary *continuation.ContinuationSummary
		if !opts.SkipContinuation && newInfo != nil && len(capturedThreads) > 0 && m.continuation != nil {
			contSummary, _ = m.continuation.Dispatch(mutCtx, connector.NewClient(newInfo), capturedThreads, opts.FallbackPrompt)
		}
		if desktopRunning && m.reloader != nil {
			_ = m.reloader.EnsureForeground()
		}

		if len(cliInstances) > 0 {
			capturedCLIThreads = restoreSnapshot(cliPath, capturedCLIThreads)
			cliSum := m.cliReloader.ResumeSnapshot(mutCtx, cliInstances, capturedCLIThreads, opts.FallbackPrompt)
			contSummary = mergeContinuationSummaries(contSummary, cliSum)
		}

		completedAt := time.Now()
		if m.continuation != nil {
			m.continuation.PruneHistory(defaultContinuationHistoryKeep)
			m.continuation.RecordSwitchCompleted(completedAt)
		}
		if m.cliContinuation != nil {
			m.cliContinuation.PruneHistory(defaultContinuationHistoryKeep)
			m.cliContinuation.RecordSwitchCompleted(completedAt)
		}

		allCapturedThreads := make([]continuation.ActiveThread, 0, len(capturedThreads)+len(capturedCLIThreads))
		allCapturedThreads = append(allCapturedThreads, capturedThreads...)
		allCapturedThreads = append(allCapturedThreads, capturedCLIThreads...)

		LogSwitchEvent(opts.TimelineDir, "switch_completed", fmt.Sprintf("switched %s -> %s", prevEmail, normTarget), map[string]any{
			"previous_email": prevEmail,
			"target_email":   normTarget,
			"hot_swapped":    hotSwapped,
			"threads":        len(allCapturedThreads),
		})

		result = &SwitchResult{
			Success:             true,
			Message:             fmt.Sprintf("Switched to %s", normTarget),
			TargetEmail:         normTarget,
			PreviousEmail:       prevEmail,
			Duration:            time.Since(start),
			ActiveThreads:       allCapturedThreads,
			HotSwapped:          hotSwapped,
			CredentialSwitched:  true,
			ContinuationSummary: contSummary,
		}
		return nil
	})
	return result, err
}
