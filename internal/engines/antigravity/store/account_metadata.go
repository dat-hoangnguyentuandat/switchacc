package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"switchacc/internal/engines/antigravity/model"
)

// UpdateAccountTier updates the tier field for an existing stored account.
func (s *AccountStore) UpdateAccountTier(email, tier string) error {
	return s.UpdateAccountTelemetryMetadata(email, tier, "", nil, nil, nil)
}

var ErrSessionChanged = errors.New("stored account session changed during refresh")

// UpdateAccountTelemetryMetadata updates tier, Cloud Code project/TOS metadata, and optionally TokenData.
func (s *AccountStore) UpdateAccountTelemetryMetadata(email, tier, projectID string, isGcpTos *bool, original, updatedToken *model.TokenData) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return fmt.Errorf("email cannot be empty")
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if original != nil {
				return ErrSessionChanged
			}
			return nil
		}
		return fmt.Errorf("failed to read account file: %w", err)
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("failed to decode account file: %w", err)
	}

	// Compare under the file lock. A late response must never replace a newer login.
	if (original != nil || updatedToken != nil) && !env.TokenData.SameSession(original) {
		return ErrSessionChanged
	}
	changed := false
	cleanTier := strings.TrimSpace(tier)
	if cleanTier != "" && cleanTier != env.Tier {
		env.Tier = cleanTier
		changed = true
	}
	cleanProject := model.SanitizeCloudCodeProjectID(projectID)
	if cleanProject != "" && cleanProject != env.ProjectID {
		env.ProjectID = cleanProject
		changed = true
	}
	if isGcpTos != nil && !boolPtrEqual(env.IsGcpTos, isGcpTos) {
		v := *isGcpTos
		env.IsGcpTos = &v
		changed = true
	}
	if updatedToken != nil && updatedToken.IsValid() && !updatedToken.SameSession(original) {
		env.TokenData = updatedToken
		changed = true
	} else if env.TokenData != nil {
		if env.TokenData.UpdateCloudCodeContext(cleanProject, isGcpTos) {
			changed = true
		}
	}

	if !changed {
		return nil
	}
	return writeEnvelopeAtomically(s.storeDir, targetPath, &env)
}

// GetAccountStatus returns the account's automation status ("on" or "off"), defaulting to "on".
func (s *AccountStore) GetAccountStatus(email string) (string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return AccountStatusOn, nil
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return AccountStatusOn, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AccountStatusOn, nil
		}
		return AccountStatusOn, fmt.Errorf("failed to read account file: %w", err)
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return AccountStatusOn, err
	}
	if strings.ToLower(strings.TrimSpace(env.Status)) == AccountStatusOff {
		return AccountStatusOff, nil
	}
	return AccountStatusOn, nil
}

// SetAccountStatus sets an account's status to "on" or "off".
func (s *AccountStore) SetAccountStatus(email, status string) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return fmt.Errorf("email cannot be empty")
	}
	normalized := strings.ToLower(strings.TrimSpace(status))
	if normalized != AccountStatusOff {
		normalized = AccountStatusOn
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return fmt.Errorf("failed to read account file: %w", err)
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if env.Status == normalized {
		return nil
	}
	env.Status = normalized
	return writeEnvelopeAtomically(s.storeDir, targetPath, &env)
}

// GetAccountTosState returns the persisted TOS-block state for email.
func (s *AccountStore) GetAccountTosState(email string) (blocked bool, source string, reason string, err error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return false, "", "", nil
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return false, "", "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, "", "", nil
		}
		return false, "", "", fmt.Errorf("failed to read account file: %w", err)
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return false, "", "", err
	}
	return env.TosBlocked, env.TosBlockSource, env.TosReason, nil
}

// SetAccountTosState marks an account as TOS-blocked with source and reason.
func (s *AccountStore) SetAccountTosState(email, source, reason string) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return fmt.Errorf("email cannot be empty")
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return err
	}
	cleanSource := strings.ToLower(strings.TrimSpace(source))
	if cleanSource == "" {
		cleanSource = "runtime"
	}
	cleanReason := strings.TrimSpace(reason)

	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return fmt.Errorf("failed to read account file: %w", err)
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if env.TosBlocked && env.TosBlockSource == cleanSource && env.TosReason == cleanReason {
		return nil
	}
	env.TosBlocked = true
	env.TosBlockSource = cleanSource
	env.TosReason = cleanReason
	return writeEnvelopeAtomically(s.storeDir, targetPath, &env)
}

// ClearAccountTosState clears the TOS-blocked flag for email.
func (s *AccountStore) ClearAccountTosState(email string) error {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return fmt.Errorf("email cannot be empty")
	}
	targetPath, err := SafeAccountPath(s.storeDir, email)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("failed to read account file: %w", err)
	}
	var env StoredAccountEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if !env.TosBlocked && env.TosBlockSource == "" && env.TosReason == "" {
		return nil
	}
	env.TosBlocked = false
	env.TosBlockSource = ""
	env.TosReason = ""
	return writeEnvelopeAtomically(s.storeDir, targetPath, &env)
}
