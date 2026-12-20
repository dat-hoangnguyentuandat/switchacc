package manager

import (
	"sort"
	"strings"

	"switchacc/internal/engines/antigravity/scanner"
	"switchacc/internal/engines/antigravity/store"
)

// SetAccountStatus sets an account's automation status ("on" or "off").
func (m *AccountManager) SetAccountStatus(email, status string) error {
	if m == nil || m.store == nil {
		return nil
	}
	return m.store.SetAccountStatus(email, status)
}

// GetAccountStatus returns an account's automation status ("on" or "off").
func (m *AccountManager) GetAccountStatus(email string) (string, error) {
	if m == nil || m.store == nil {
		return store.AccountStatusOn, nil
	}
	return m.store.GetAccountStatus(email)
}

// RemoveAccount deletes an account from the store and marks it deleted-offline to suppress immediate re-capture.
func (m *AccountManager) RemoveAccount(email string) error {
	norm := normalizeIdentity(email)
	if norm == "" {
		return nil
	}
	if m.store != nil {
		if err := m.store.DeleteAccount(norm); err != nil {
			return err
		}
	}
	if m.discoveredStore != nil {
		_ = m.discoveredStore.SetDiscoveredAdded(norm, false)
	}
	m.mu.Lock()
	m.deletedOfflineEmails[norm] = true
	delete(m.trackedAccounts, norm)
	delete(m.storedSnapshot, norm)
	m.mu.Unlock()
	return nil
}

// ScanChromeAccounts scans Chrome profiles for Google accounts and records any newly discovered emails.
func (m *AccountManager) ScanChromeAccounts() ([]scanner.ChromeAccountInfo, error) {
	if m == nil {
		return nil, nil
	}
	m.mu.RLock()
	chromeDir := m.chromeDir
	m.mu.RUnlock()

	accounts, err := scanner.ScanChromeAccountDetails(chromeDir)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	for _, acc := range accounts {
		email := normalizeIdentity(acc.Email)
		if email == "" {
			continue
		}
		if strings.TrimSpace(acc.ProfileDir) != "" {
			m.chromeProfiles[email] = strings.TrimSpace(acc.ProfileDir)
		}
	}
	m.mu.Unlock()

	if m.discoveredStore != nil {
		for _, acc := range accounts {
			email := normalizeIdentity(acc.Email)
			if email == "" {
				continue
			}
			_, _ = m.discoveredStore.RecordMissing(email)
		}
	}
	return accounts, nil
}

// GetCandidateAccounts returns discovered Chrome accounts alongside their stored/added status.
func (m *AccountManager) GetCandidateAccounts() ([]CandidateAccountItem, error) {
	if m == nil {
		return nil, nil
	}
	storedSet := make(map[string]bool)
	if m.store != nil {
		if emails, err := m.store.ListAccounts(); err == nil {
			for _, e := range emails {
				storedSet[normalizeIdentity(e)] = true
			}
		}
	}

	byEmail := make(map[string]CandidateAccountItem)
	if m.discoveredStore != nil {
		if recs, err := m.discoveredStore.ListDiscoveredRecords(); err == nil {
			for _, rec := range recs {
				e := normalizeIdentity(rec.Email)
				if e == "" {
					continue
				}
				hasTok := storedSet[e]
				byEmail[e] = CandidateAccountItem{
					Email:      e,
					HasToken:   hasTok,
					Added:      rec.Added || hasTok,
					FileExists: true,
				}
			}
		}
	}

	out := make([]CandidateAccountItem, 0, len(byEmail))
	for _, item := range byEmail {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Email < out[j].Email
	})
	return out, nil
}

// AddDiscoveredAccount marks a discovered email as added and clears any deleted-offline tombstone.
func (m *AccountManager) AddDiscoveredAccount(email string) error {
	norm := normalizeIdentity(email)
	if norm == "" {
		return nil
	}
	m.clearDeletedOffline(norm)
	if m.discoveredStore != nil {
		return m.discoveredStore.SaveDiscovered(norm, true)
	}
	return nil
}

// DeleteDiscoveredAccount removes a discovered email record.
func (m *AccountManager) DeleteDiscoveredAccount(email string) error {
	norm := normalizeIdentity(email)
	if norm == "" {
		return nil
	}
	if m.discoveredStore != nil {
		return m.discoveredStore.DeleteDiscovered(norm)
	}
	return nil
}

func (m *AccountManager) isDeletedOffline(email string) bool {
	norm := normalizeIdentity(email)
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.deletedOfflineEmails[norm]
}

func (m *AccountManager) clearDeletedOffline(email string) {
	norm := normalizeIdentity(email)
	m.mu.Lock()
	delete(m.deletedOfflineEmails, norm)
	m.mu.Unlock()
}
