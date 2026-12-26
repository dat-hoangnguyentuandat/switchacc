package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"switchacc/internal/core/storage"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/platform/credentialio"
)

var (
	ErrAccountNotFound   = errors.New("account not found in codex store")
	ErrCorruptedFile     = errors.New("corrupted codex account store file")
	ErrCASConflict       = errors.New("cas revision conflict in codex account store")
	ErrIdentityConflict  = errors.New("identity conflict: account_id mismatch for email")
	ErrFilenameCollision = errors.New("filename collision detected in codex account store")
	ErrPathTraversal     = errors.New("potential path traversal detected")
	ErrInvalidEmail      = errors.New("invalid or empty email")
	ErrStaleGeneration   = errors.New("cannot overwrite pending reauth credential generation")
)

var (
	invalidFilenameChars = regexp.MustCompile(`[^a-z0-9_.@+-]`)
	consecutiveDots      = regexp.MustCompile(`\.{2,}`)
	windowsReservedNames = map[string]struct{}{
		"con": {}, "prn": {}, "aux": {}, "nul": {},
		"com1": {}, "com2": {}, "com3": {}, "com4": {}, "com5": {},
		"com6": {}, "com7": {}, "com8": {}, "com9": {},
		"lpt1": {}, "lpt2": {}, "lpt3": {}, "lpt4": {}, "lpt5": {},
		"lpt6": {}, "lpt7": {}, "lpt8": {}, "lpt9": {},
	}
)

type AccountStore interface {
	DeleteAccount(email string) error
	GetAccount(email string) (*model.CodexAccountEnvelope, error)
	GetAccountStatus(email string) (string, error)
	GetStoreDir() string
	HasAccount(email string) bool
	ListAccounts() ([]*model.CodexAccountEnvelope, error)
	MergeActiveCredential(email string, active *model.CodexAccountEnvelope) error
	SaveAccount(email string, env *model.CodexAccountEnvelope) error
	SetAccountStatus(email string, status string) error
}

type accountStore struct {
	storeDir    string
	mu          sync.RWMutex
	coordinator model.Coordinator
}

func GetDefaultCodexStoreDir() string {
	wd, _ := os.Getwd()
	exe, _ := os.Executable()
	override := os.Getenv("CODEX_STORE_DIR")
	return storage.ResolveCodexStoreDir(override, wd, exe)
}

func NewAccountStore(storeDir string) (AccountStore, error) {
	if strings.TrimSpace(storeDir) == "" {
		storeDir = GetDefaultCodexStoreDir()
	}
	if strings.TrimSpace(storeDir) == "" {
		return nil, errors.New("cannot determine codex store directory; set CODEX_STORE_DIR")
	}
	absDir, err := filepath.Abs(storeDir)
	if err != nil {
		return nil, fmt.Errorf("resolve codex store directory: %w", err)
	}
	if err := credentialio.PrivateDir(absDir); err != nil {
		return nil, fmt.Errorf("create codex store directory %s: %w", absDir, err)
	}
	return &accountStore{storeDir: absDir}, nil
}

func (s *accountStore) GetStoreDir() string {
	return s.storeDir
}

func SanitizeFilename(email string) string {
	cleaned := strings.ToLower(strings.TrimSpace(email))
	cleaned = strings.ReplaceAll(cleaned, "\\", "_")
	cleaned = strings.ReplaceAll(cleaned, "/", "_")
	cleaned = filepath.Base(cleaned)
	cleaned = invalidFilenameChars.ReplaceAllString(cleaned, "_")
	cleaned = consecutiveDots.ReplaceAllString(cleaned, ".")
	cleaned = strings.Trim(cleaned, ". ")
	if cleaned == "" {
		return "unknown_account.json"
	}
	base := strings.TrimSuffix(cleaned, ".json")
	if _, reserved := windowsReservedNames[base]; reserved {
		cleaned = "_" + cleaned
	}
	if !strings.HasSuffix(cleaned, ".json") {
		cleaned += ".json"
	}
	return cleaned
}

func SafeAccountPath(storeDir, email string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return "", ErrInvalidEmail
	}
	if strings.Contains(norm, "..") || strings.ContainsAny(norm, `/\`) {
		return "", ErrPathTraversal
	}
	absDir, err := filepath.Abs(storeDir)
	if err != nil {
		return "", fmt.Errorf("resolve store dir: %w", err)
	}
	fileName := SanitizeFilename(norm)
	target := filepath.Join(absDir, fileName)
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("resolve target path: %w", err)
	}
	rel, err := filepath.Rel(absDir, absTarget)
	if err != nil || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") || filepath.Dir(absTarget) != absDir {
		return "", ErrPathTraversal
	}
	if err := credentialio.CheckPath(absTarget); err != nil {
		return "", err
	}
	return absTarget, nil
}

func (s *accountStore) SaveAccount(email string, env *model.CodexAccountEnvelope) error {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return ErrInvalidEmail
	}
	if env == nil || len(env.AuthData) == 0 {
		return errors.New("auth_data cannot be empty")
	}
	authEmail, authAccID, err := model.ValidateAuth(env.AuthData)
	if err != nil {
		return err
	}
	if !strings.EqualFold(authEmail, norm) {
		return fmt.Errorf("%w: credential email %s does not match %s", ErrIdentityConflict, authEmail, norm)
	}
	targetPath, err := SafeAccountPath(s.storeDir, norm)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	next := env.Clone()
	next.Email = norm
	next.SavedAt = now
	if next.Generation == "" {
		next.Generation = model.CredentialGeneration(next.AuthData)
	}
	if next.Status == "" {
		next.Status = "on"
	}

	raw, readErr := credentialio.Read(targetPath)
	if readErr == nil {
		var existing model.CodexAccountEnvelope
		if err := json.Unmarshal(raw, &existing); err != nil {
			return fmt.Errorf("unmarshal existing account file: %w", err)
		}
		if existing.Email != "" && !strings.EqualFold(existing.Email, norm) {
			return ErrFilenameCollision
		}
		if _, existingAccID, valErr := model.ValidateAuth(existing.AuthData); valErr == nil {
			if existingAccID != "" && authAccID != "" && existingAccID != authAccID {
				return ErrIdentityConflict
			}
		}
		if env.Revision > 0 && existing.Revision > 0 && env.Revision != existing.Revision {
			return ErrCASConflict
		}
		if next.CreatedAt.IsZero() {
			if !existing.CreatedAt.IsZero() {
				next.CreatedAt = existing.CreatedAt
			} else {
				next.CreatedAt = now
			}
		}
		if env.Status == "" && existing.Status != "" {
			next.Status = existing.Status
		}
		if next.PlanType == "" {
			next.PlanType = existing.PlanType
		}
		next.Revision = existing.Revision + 1
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return fmt.Errorf("read account file: %w", readErr)
	} else {
		if next.CreatedAt.IsZero() {
			next.CreatedAt = now
		}
		next.Revision = 1
	}

	if err := s.atomicWriteEnvelope(targetPath, next); err != nil {
		return err
	}
	env.Email = next.Email
	env.Status = next.Status
	env.PlanType = next.PlanType
	env.SavedAt = next.SavedAt
	env.CreatedAt = next.CreatedAt
	env.Revision = next.Revision
	env.Generation = next.Generation
	return nil
}

func (s *accountStore) GetAccount(email string) (*model.CodexAccountEnvelope, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return nil, ErrInvalidEmail
	}
	targetPath, err := SafeAccountPath(s.storeDir, norm)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := credentialio.Read(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrAccountNotFound
		}
		return nil, fmt.Errorf("read account file: %w", err)
	}
	var env model.CodexAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptedFile, err)
	}
	if env.Email != "" && !strings.EqualFold(env.Email, norm) {
		return nil, ErrFilenameCollision
	}
	if env.Status == "" {
		env.Status = "on"
	}
	if env.Generation == "" && len(env.AuthData) > 0 {
		env.Generation = model.CredentialGeneration(env.AuthData)
	}
	return &env, nil
}

func (s *accountStore) HasAccount(email string) bool {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return false
	}
	targetPath, err := SafeAccountPath(s.storeDir, norm)
	if err != nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	info, err := os.Stat(targetPath)
	return err == nil && !info.IsDir()
}

func (s *accountStore) ListAccounts() ([]*model.CodexAccountEnvelope, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.storeDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read codex store dir: %w", err)
	}

	accounts := make([]*model.CodexAccountEnvelope, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".json") || strings.HasPrefix(lower, "codex_tmp_") || strings.HasPrefix(lower, "acc_tmp_") {
			continue
		}
		fullPath := filepath.Join(s.storeDir, name)
		raw, err := credentialio.Read(fullPath)
		if err != nil {
			continue
		}
		var env model.CodexAccountEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		if env.Email == "" {
			continue
		}
		expectedPath, err := SafeAccountPath(s.storeDir, env.Email)
		if err != nil || !strings.EqualFold(expectedPath, fullPath) {
			continue
		}
		authEmail, _, err := model.ValidateAuth(env.AuthData)
		if err != nil || !strings.EqualFold(authEmail, env.Email) {
			continue
		}
		if env.Status == "" {
			env.Status = "on"
		}
		if env.Generation == "" {
			env.Generation = model.CredentialGeneration(env.AuthData)
		}
		cp := env
		accounts = append(accounts, &cp)
	}

	sort.Slice(accounts, func(i, j int) bool {
		if !accounts[i].CreatedAt.Equal(accounts[j].CreatedAt) {
			return accounts[i].CreatedAt.Before(accounts[j].CreatedAt)
		}
		return strings.ToLower(accounts[i].Email) < strings.ToLower(accounts[j].Email)
	})
	return accounts, nil
}

func (s *accountStore) DeleteAccount(email string) error {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return ErrInvalidEmail
	}
	targetPath, err := SafeAccountPath(s.storeDir, norm)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := os.Stat(targetPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrAccountNotFound
		}
		return fmt.Errorf("stat account file: %w", err)
	}
	if err := os.Remove(targetPath); err != nil {
		return fmt.Errorf("remove account file: %w", err)
	}
	return nil
}

func (s *accountStore) GetAccountStatus(email string) (string, error) {
	acc, err := s.GetAccount(email)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(acc.Status, "off") {
		return "off", nil
	}
	return "on", nil
}

func (s *accountStore) SetAccountStatus(email string, status string) error {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return ErrInvalidEmail
	}
	statusNorm := strings.ToLower(strings.TrimSpace(status))
	if statusNorm != "on" && statusNorm != "off" {
		return fmt.Errorf("invalid account status: %q", status)
	}
	targetPath, err := SafeAccountPath(s.storeDir, norm)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := credentialio.Read(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrAccountNotFound
		}
		return fmt.Errorf("read account file: %w", err)
	}
	var env model.CodexAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("%w: %v", ErrCorruptedFile, err)
	}
	env.Status = statusNorm
	env.SavedAt = time.Now().UTC()
	env.Revision++
	return s.atomicWriteEnvelope(targetPath, &env)
}

func (s *accountStore) MergeActiveCredential(email string, active *model.CodexAccountEnvelope) error {
	if active == nil || len(active.AuthData) == 0 {
		return errors.New("missing credential")
	}
	if _, _, err := model.ValidateAuth(active.AuthData); err != nil {
		return err
	}
	existing, err := s.GetAccount(email)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			return s.SaveAccount(email, active)
		}
		return err
	}
	_, oldID, err := model.ValidateAuth(existing.AuthData)
	if err == nil {
		activeEmail, newID, valErr := model.ValidateAuth(active.AuthData)
		if valErr != nil || !strings.EqualFold(activeEmail, email) || newID != oldID {
			return ErrIdentityConflict
		}
		if !model.NewerCredential(active.AuthData, existing.AuthData) {
			return nil
		}
	}
	merged := active.Clone()
	merged.Status = existing.Status
	merged.CreatedAt = existing.CreatedAt
	if merged.PlanType == "" {
		merged.PlanType = existing.PlanType
	}
	merged.Revision = existing.Revision
	return s.SaveAccount(email, merged)
}

func (s *accountStore) atomicWriteEnvelope(path string, env *model.CodexAccountEnvelope) error {
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	return credentialio.Write(path, data)
}
