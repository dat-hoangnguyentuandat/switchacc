package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"switchacc/internal/core/storage"
	"switchacc/internal/engines/antigravity/model"
)

const (
	AccountStatusOn  = "on"
	AccountStatusOff = "off"
)

// StoredAccountEnvelope is the on-disk JSON schema for an Antigravity account file.
type StoredAccountEnvelope struct {
	Email          string           `json:"email"`
	Tier           string           `json:"tier,omitempty"`
	ProjectID      string           `json:"project_id,omitempty"`
	IsGcpTos       *bool            `json:"is_gcp_tos,omitempty"`
	Status         string           `json:"status,omitempty"`
	TosBlocked     bool             `json:"tos_blocked,omitempty"`
	TosBlockSource string           `json:"tos_block_source,omitempty"`
	TosReason      string           `json:"tos_reason,omitempty"`
	SavedAt        float64          `json:"saved_at"`
	TokenData      *model.TokenData `json:"token_data"`
}

// AccountStore manages persisted Antigravity account JSON envelopes.
type AccountStore struct {
	storeDir string
	dataRoot string
	mu       sync.RWMutex
}

// NewAccountStore creates and initializes an AccountStore at storeDir (or default if empty).
func NewAccountStore(storeDir string) (*AccountStore, error) {
	dir := strings.TrimSpace(storeDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv(envStoreDir))
	}
	if dir == "" {
		dir = GetDefaultStoreDir()
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("failed resolving account store directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed creating account store directory %s: %w", absDir, err)
	}
	dataRoot := storage.ResolveDataRootDir(absDir)
	if strings.TrimSpace(dataRoot) == "" {
		dataRoot = filepath.Dir(absDir)
	}
	return &AccountStore{
		storeDir: absDir,
		dataRoot: dataRoot,
	}, nil
}

// GetStoreDir returns the account store directory path.
func (s *AccountStore) GetStoreDir() string {
	if s == nil {
		return ""
	}
	return s.storeDir
}

// GetDataRootDir returns the parent data root directory.
func (s *AccountStore) GetDataRootDir() string {
	if s == nil {
		return ""
	}
	if strings.TrimSpace(s.dataRoot) != "" {
		return s.dataRoot
	}
	return filepath.Dir(s.storeDir)
}

// GetDiscoveredStoreDir returns the directory for discovered Chrome accounts.
func (s *AccountStore) GetDiscoveredStoreDir() string {
	return filepath.Join(s.GetDataRootDir(), "discovered_accounts")
}

// SaveAccount persists an account token envelope unconditionally.
func (s *AccountStore) SaveAccount(email string, token *model.TokenData) error {
	_, err := s.saveAccount(email, token, saveExplicit)
	return err
}

// SaveAccountIfChanged captures a live credential only when it can safely supersede the stored session.
func (s *AccountStore) SaveAccountIfChanged(email string, token *model.TokenData) (bool, error) {
	return s.saveAccount(email, token, saveCapture)
}

type saveMode uint8

const (
	saveExplicit saveMode = iota
	saveCapture
	saveLogin
)

// SaveLogin re-enables an account in the same write that commits its verified grant.
func (s *AccountStore) SaveLogin(email string, token *model.TokenData) error {
	_, err := s.saveAccount(email, token, saveLogin)
	return err
}

func (s *AccountStore) saveAccount(email string, token *model.TokenData, mode saveMode) (bool, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return false, fmt.Errorf("email cannot be empty")
	}
	if token == nil || !token.IsValid() {
		return false, fmt.Errorf("token data is invalid")
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	env := StoredAccountEnvelope{
		Email:     email,
		ProjectID: model.SanitizeCloudCodeProjectID(token.ProjectID),
		IsGcpTos:  token.IsGcpTos,
		SavedAt:   float64(time.Now().UnixNano()) / 1e9,
		TokenData: token,
	}

	if existingBytes, rerr := os.ReadFile(targetPath); rerr == nil {
		var existing StoredAccountEnvelope
		if uerr := json.Unmarshal(existingBytes, &existing); uerr == nil {
			if mode == saveCapture && existing.TokenData.IsValid() {
				old := existing.TokenData
				// A background capture is never authoritative over a newer login.
				if (!old.Unified && token.Unified) ||
					(old.RefreshToken != "" && strings.TrimSpace(token.RefreshToken) == "") ||
					(!old.Expiry.IsZero() && !token.Expiry.After(old.Expiry)) ||
					(!token.Expiry.IsZero() && !token.Expiry.After(time.Now())) {
					return false, nil
				}
			}
			env.Tier = existing.Tier
			env.Status = existing.Status
			env.TosBlocked = existing.TosBlocked
			env.TosBlockSource = existing.TosBlockSource
			env.TosReason = existing.TosReason
			if env.ProjectID == "" {
				env.ProjectID = model.SanitizeCloudCodeProjectID(existing.ProjectID)
			}
			if env.IsGcpTos == nil {
				env.IsGcpTos = existing.IsGcpTos
			}
			if mode == saveCapture && existing.TokenData != nil && tokensEquivalent(existing.TokenData, token) &&
				existing.ProjectID == env.ProjectID && boolPtrEqual(existing.IsGcpTos, env.IsGcpTos) {
				return false, nil
			}
		}
	}

	if mode == saveLogin && strings.EqualFold(strings.TrimSpace(env.Status), AccountStatusOff) {
		env.Status = AccountStatusOn
	}
	if err := writeEnvelopeAtomically(s.storeDir, targetPath, &env); err != nil {
		return false, err
	}
	return true, nil
}

func tokensEquivalent(a, b *model.TokenData) bool {
	if a == nil || b == nil {
		return a == b
	}
	return strings.TrimSpace(a.AccessToken) == strings.TrimSpace(b.AccessToken) &&
		strings.TrimSpace(a.RefreshToken) == strings.TrimSpace(b.RefreshToken) &&
		strings.TrimSpace(a.IDToken) == strings.TrimSpace(b.IDToken) &&
		a.Expiry.Equal(b.Expiry) &&
		a.Unified == b.Unified &&
		model.SanitizeCloudCodeProjectID(a.ProjectID) == model.SanitizeCloudCodeProjectID(b.ProjectID) &&
		boolPtrEqual(a.IsGcpTos, b.IsGcpTos)
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func writeEnvelopeAtomically(dir, targetPath string, env *StoredAccountEnvelope) error {
	tmp, err := os.CreateTemp(dir, "acc_tmp_*.json")
	if err != nil {
		return fmt.Errorf("failed to create temporary file for atomic write: %w", err)
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(env); err != nil {
		return fmt.Errorf("failed to encode account envelope: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("failed to sync temp file to disk: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("failed to rename temp file to target %s: %w", targetPath, err)
	}
	success = true
	return nil
}

// GetAccount loads the TokenData for email.
func (s *AccountStore) GetAccount(email string) (*model.TokenData, error) {
	env, err := s.GetAccountEnvelope(email)
	if err != nil {
		return nil, err
	}
	if env == nil || env.TokenData == nil {
		return nil, os.ErrNotExist
	}
	return env.TokenData, nil
}

// GetAccountEnvelope loads the full StoredAccountEnvelope for email.
func (s *AccountStore) GetAccountEnvelope(email string) (*StoredAccountEnvelope, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return nil, fmt.Errorf("email cannot be empty")
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return nil, err
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("failed to decode account file %s: %w", targetPath, err)
	}
	if env.TokenData != nil {
		if env.TokenData.ProjectID == "" && env.ProjectID != "" {
			env.TokenData.ProjectID = model.SanitizeCloudCodeProjectID(env.ProjectID)
		}
		if env.TokenData.IsGcpTos == nil && env.IsGcpTos != nil {
			v := *env.IsGcpTos
			env.TokenData.IsGcpTos = &v
		}
	}
	return &env, nil
}

// HasAccount reports whether an account file exists for email.
func (s *AccountStore) HasAccount(email string) bool {
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	info, err := os.Stat(targetPath)
	return err == nil && !info.IsDir()
}

// DeleteAccount removes the stored account file for email.
func (s *AccountStore) DeleteAccount(email string) error {
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(targetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to delete account file: %w", err)
	}
	return nil
}

// ListAccounts returns all valid stored account emails in sorted order.
func (s *AccountStore) ListAccounts() ([]string, error) {
	emails, _, err := s.listAccounts()
	return emails, err
}

// ListAccountsWithErrors returns all valid stored account emails plus per-file decode errors.
func (s *AccountStore) ListAccountsWithErrors() ([]string, map[string]error, error) {
	return s.listAccounts()
}

func (s *AccountStore) listAccounts() ([]string, map[string]error, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.storeDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	emails := make([]string, 0, len(entries))
	errs := make(map[string]error)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".json") || strings.HasPrefix(lower, "acc_tmp_") {
			continue
		}
		fullPath := filepath.Join(s.storeDir, name)
		raw, rerr := os.ReadFile(fullPath)
		if rerr != nil {
			errs[name] = rerr
			continue
		}
		var env StoredAccountEnvelope
		if uerr := json.Unmarshal(raw, &env); uerr != nil {
			errs[name] = uerr
			continue
		}
		email := strings.TrimSpace(strings.ToLower(env.Email))
		if email == "" {
			errs[name] = fmt.Errorf("missing email in account file")
			continue
		}
		emails = append(emails, email)
	}
	sort.Strings(emails)
	return emails, errs, nil
}

// FindEmailByToken searches stored accounts for one matching token's refresh or access token.
func (s *AccountStore) FindEmailByToken(token *model.TokenData) (string, bool) {
	if token == nil || !token.IsValid() {
		return "", false
	}
	wantRefresh := strings.TrimSpace(token.RefreshToken)
	wantAccess := strings.TrimSpace(token.AccessToken)

	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.storeDir)
	if err != nil {
		return "", false
	}
	var accessMatch string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(s.storeDir, entry.Name()))
		if rerr != nil {
			continue
		}
		var env StoredAccountEnvelope
		if uerr := json.Unmarshal(raw, &env); uerr != nil || env.TokenData == nil {
			continue
		}
		email := strings.TrimSpace(strings.ToLower(env.Email))
		if email == "" {
			continue
		}
		if wantRefresh != "" && strings.TrimSpace(env.TokenData.RefreshToken) == wantRefresh {
			return email, true
		}
		if wantAccess != "" && strings.TrimSpace(env.TokenData.AccessToken) == wantAccess && accessMatch == "" {
			accessMatch = email
		}
	}
	if accessMatch != "" {
		return accessMatch, true
	}
	return "", false
}
