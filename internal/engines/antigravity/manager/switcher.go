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
		targetTok, gerr := m.store.GetAccount(normTarget)
		if gerr != nil || targetTok == nil || !targetTok.IsValid() {
			return fmt.Errorf("target account not found in account store: %s", normTarget)
		}

		// 1. Capture previous active identity and save latest live token if applicable
		prevEmail, _, _ := m.captureSessionInternal(mutCtx)

		// 2. Refresh target token before writing to live slots
		tokCopy := *targetTok
		if refreshed, rerr := connector.EnsureFreshToken(mutCtx, m.oauthRefresher, &tokCopy); rerr == nil && refreshed {
			_ = m.store.SaveAccount(normTarget, &tokCopy)
		}

		// 3. Capture active desktop & CLI threads + running CLI instances before credential swap
		var capturedThreads []continuation.ActiveThread
		if !opts.SkipContinuation && m.continuation != nil {
			_, threads, _ := m.continuation.CaptureSnapshot(continuation.CaptureRequest{
				Now:              time.Now(),
				InterruptedHints: opts.InterruptedHints,
				IsFreeAccount:    opts.IsFreeAccount,
			})
			capturedThreads = threads
		}

		var capturedCLIThreads []continuation.ActiveThread
		if !opts.SkipContinuation && m.cliContinuation != nil {
			_, cliThreads, _ := m.cliContinuation.CaptureSnapshot(continuation.CaptureRequest{
				Now:              time.Now(),
				InterruptedHints: opts.InterruptedHints,
				IsFreeAccount:    opts.IsFreeAccount,
			})
			capturedCLIThreads = cliThreads
		}

		var cliInstances []clireloader.CLIInstance
		if m.cliReloader != nil && m.cliReloader.HasRunningCLI() {
			cliInstances, _ = m.cliReloader.CaptureInstances()
			if len(cliInstances) > 0 {
				_ = m.cliReloader.StopInstances(mutCtx, cliInstances)
			}
		}

		relaunchStoppedCLI := func() {
			if len(cliInstances) > 0 && m.cliReloader != nil {
				_, _ = m.cliReloader.RelaunchAndContinue(mutCtx, cliInstances, "")
			}
		}

		// 3b. Best-effort pre-switch AuthLogout on running desktop LS before writing new credentials
		desktopRunning := m.isDesktopRunning(mutCtx)
		if desktopRunning {
			if info, derr := m.discoverLanguageServer(mutCtx); derr == nil && info != nil {
				_ = connector.NewClient(info).AuthLogout(mutCtx)
			}
		}

		// 4. Write target token to live credential slots and enforce consistency verification
		writer := m.wincredWriter
		if writer == nil {
			writer = wincred.WriteToken
		}
		if werr := writer(&tokCopy); werr != nil {
			relaunchStoppedCLI()
			return fmt.Errorf("failed writing live credential for %s: %w", normTarget, werr)
		}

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

		// 5. Sync desktop app storage (including isGcpTos)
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

		// 6. Reload language server if desktop is running: A2 Hot-Sync -> A1 Kill LS fallback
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

		// 7. Dispatch continuation for captured desktop and CLI threads
		var contSummary *continuation.ContinuationSummary
		if !opts.SkipContinuation && newInfo != nil {
			client := connector.NewClient(newInfo)
			if len(capturedThreads) > 0 && m.continuation != nil {
				sum, _ := m.continuation.Dispatch(mutCtx, client, capturedThreads, opts.FallbackPrompt)
				contSummary = mergeContinuationSummaries(contSummary, sum)
			}
			if len(capturedCLIThreads) > 0 && m.cliContinuation != nil {
				cliSum, _ := m.cliContinuation.Dispatch(mutCtx, client, capturedCLIThreads, opts.FallbackPrompt)
				contSummary = mergeContinuationSummaries(contSummary, cliSum)
			}
		}
		if desktopRunning && m.reloader != nil {
			_ = m.reloader.EnsureForeground()
		}

		// 8. Relaunch captured CLI instances
		if len(cliInstances) > 0 && m.cliReloader != nil {
			_, _ = m.cliReloader.RelaunchAndContinue(mutCtx, cliInstances, opts.FallbackPrompt)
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
