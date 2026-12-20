package manager

import (
	"context"
	"sort"
	"strings"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/store"
)

func (m *AccountManager) resolveActiveIdentity(ctx context.Context) (activeEmail, source string, serverInfo *connector.ServerInfo, lsRunning bool, warningCodes []string) {
	cands, cerr := m.readCredentialCandidates()
	if cerr != nil {
		if code := credentialErrorCode(cerr); code != "" {
			warningCodes = append(warningCodes, code)
		}
	}
	cands = m.enrichCredentialCandidates(ctx, cands)
	probed, info, running := m.probeLiveIdentity(ctx)
	active, src := m.resolveIdentityFromProbed(ctx, probed, cands)
	return active, src, info, running, warningCodes
}

// SyncAndGetAccountStates reconciles stored accounts, live credentials, and Chrome-discovered accounts into an AccountOverview.
func (m *AccountManager) SyncAndGetAccountStates(ctx context.Context) (*AccountOverview, error) {
	var overview *AccountOverview
	err := m.session.read(ctx, func(readCtx context.Context, rev uint64) error {
		cands, cerr := m.readCredentialCandidates()
		var warningCodes []string
		var warnings []string
		if cerr != nil {
			if code := credentialErrorCode(cerr); code != "" {
				warningCodes = append(warningCodes, code)
			}
		}
		cands = m.enrichCredentialCandidates(readCtx, cands)
		probed, serverInfo, lsRunning := m.probeLiveIdentity(readCtx)
		activeEmail, idSource := m.resolveIdentityFromProbed(readCtx, probed, cands)

		var newlyCaptured []string
		if activeEmail != "" {
			if captured, capErr := m.captureSessionWithCandidates(readCtx, activeEmail, cands); capErr == nil && captured {
				newlyCaptured = append(newlyCaptured, activeEmail)
			}
		}

		itemsByEmail := make(map[string]AccountDisplayItem)

		// 1. Load stored accounts
		if m.store != nil {
			storedEmails, listErrs, _ := m.store.ListAccountsWithErrors()
			for fname, lerr := range listErrs {
				warnings = append(warnings, fname+": "+lerr.Error())
			}
			for _, email := range storedEmails {
				norm := normalizeIdentity(email)
				env, gerr := m.store.GetAccountEnvelope(norm)
				if gerr != nil || env == nil {
					continue
				}
				status := strings.ToLower(strings.TrimSpace(env.Status))
				if status != store.AccountStatusOff {
					status = store.AccountStatusOn
				}
				hasTok := env.TokenData != nil && env.TokenData.IsValid()
				state := model.AccountStateReady
				if norm == activeEmail {
					state = model.AccountStateActive
				} else if !hasTok {
					state = model.AccountStateNeedsLogin
				}
				itemsByEmail[norm] = AccountDisplayItem{
					Email:    norm,
					State:    state,
					Status:   status,
					IsActive: norm == activeEmail,
					HasToken: hasTok,
					Tier:     env.Tier,
				}
			}
		}

		// 2. Overlay Chrome profile metadata and discovered accounts
		if m.discoveredStore != nil {
			if recs, derr := m.discoveredStore.ListDiscoveredRecords(); derr == nil {
				for _, rec := range recs {
					norm := normalizeIdentity(rec.Email)
					if norm == "" {
						continue
					}
					if _, exists := itemsByEmail[norm]; !exists && rec.Added {
						itemsByEmail[norm] = AccountDisplayItem{
							Email:    norm,
							State:    model.AccountStateNeedsLogin,
							Status:   store.AccountStatusOn,
							IsActive: norm == activeEmail,
							HasToken: false,
						}
					}
				}
			}
		}

		m.mu.RLock()
		for email, item := range itemsByEmail {
			if prof, ok := m.chromeProfiles[email]; ok && item.ProfileDir == "" {
				item.ProfileDir = prof
				itemsByEmail[email] = item
			}
		}
		m.mu.RUnlock()

		accounts := make([]AccountDisplayItem, 0, len(itemsByEmail))
		for _, item := range itemsByEmail {
			accounts = append(accounts, item)
		}
		sort.Slice(accounts, func(i, j int) bool {
			if accounts[i].IsActive != accounts[j].IsActive {
				return accounts[i].IsActive
			}
			return accounts[i].Email < accounts[j].Email
		})

		overview = &AccountOverview{
			Versioned:             true,
			Revision:              rev,
			IdentitySource:        idSource,
			WarningCodes:          warningCodes,
			ActiveEmail:           activeEmail,
			NewlyCapturedEmails:   newlyCaptured,
			Accounts:              accounts,
			LanguageServerRunning: lsRunning,
			CLIRunning:            m.HasRunningCLI(),
			ServerInfo:            serverInfo,
			Warnings:              warnings,
		}
		return nil
	})
	return overview, err
}
