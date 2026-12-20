package wincred

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/platform/secretstore"
)

const (
	DefaultTarget        = secretstore.DefaultAntigravityTarget
	DefaultUnifiedTarget = secretstore.DefaultAntigravityUnifiedTarget

	defaultUserName        = "antigravity"
	defaultUnifiedUserName = "antigravity-unified"
)

var (
	ErrNotFound        = secretstore.ErrNotFound
	ErrInvalidPayload  = secretstore.ErrInvalidPayload
	ErrEmptyTarget     = secretstore.ErrEmptyTarget
	ErrPayloadTooLarge = secretstore.ErrPayloadTooLarge
)

// TokenSource identifies which credential slot a TokenData was read from.
type TokenSource string

const (
	TokenSourceUnifiedKeyring         TokenSource = "unified_keyring"
	TokenSourceKeyring                TokenSource = "keyring"
	TokenSourceUnifiedFileFallback    TokenSource = "unified_file_fallback"
	TokenSourceFileFallback           TokenSource = "file_fallback"
	TokenSourceUnifiedCLIFileFallback TokenSource = "unified_cli_file_fallback"
	TokenSourceCLIFileFallback        TokenSource = "cli_file_fallback"
)

// IsCLIFileFallback reports whether the token source is one of the CLI file-fallback slots.
func (s TokenSource) IsCLIFileFallback() bool {
	return s == TokenSourceCLIFileFallback || s == TokenSourceUnifiedCLIFileFallback
}

// TokenCandidate pairs a parsed TokenData with the slot it originated from.
type TokenCandidate struct {
	Token  *model.TokenData
	Source TokenSource
}

type keyringHooks struct {
	target        string
	unifiedTarget string
	readTarget    func(target string) (*model.TokenData, error)
	writeTarget   func(target, userName string, token *model.TokenData) error
	deleteTarget  func(target string) error
}

var (
	hooksMu sync.RWMutex
	hooks   = keyringHooks{
		target:        DefaultTarget,
		unifiedTarget: DefaultUnifiedTarget,
		readTarget:    ReadTokenTarget,
		writeTarget:   WriteTokenTarget,
		deleteTarget:  DeleteTokenTarget,
	}
)

func activeKeyringHooks() keyringHooks {
	hooksMu.RLock()
	defer hooksMu.RUnlock()
	return hooks
}

func isPayloadOrUnmarshalErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrInvalidPayload) {
		return true
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return true
	}
	var typeErr *json.UnmarshalTypeError
	return errors.As(err, &typeErr)
}

func markTokenSlot(tok *model.TokenData, unified bool) {
	if tok == nil {
		return
	}
	tok.Unified = unified
	if len(tok.RawPayload) == 0 {
		return
	}
	var m map[string]any
	if err := json.Unmarshal(tok.RawPayload, &m); err != nil || m == nil {
		return
	}
	if unified {
		m["unified"] = true
	} else {
		delete(m, "unified")
	}
	if updated, err := json.Marshal(m); err == nil {
		tok.RawPayload = json.RawMessage(updated)
	}
}

func prepareTokenForSlotWrite(token *model.TokenData) *model.TokenData {
	if token == nil {
		return nil
	}
	cp := *token
	if len(token.RawPayload) > 0 {
		cp.RawPayload = append(json.RawMessage(nil), token.RawPayload...)
	}
	if strings.TrimSpace(cp.WriterID) == "" {
		cp.WriterID = model.GenerateWriterID()
	}
	return &cp
}

// ReadTokenTarget reads and validates a TokenData from a specific platform secret store target.
func ReadTokenTarget(target string) (*model.TokenData, error) {
	raw, err := secretstore.ReadRaw(target)
	if err != nil {
		return nil, err
	}
	var tok model.TokenData
	if err := json.Unmarshal(raw, &tok); err != nil {
		return nil, err
	}
	if !tok.IsValid() {
		return nil, ErrInvalidPayload
	}
	return &tok, nil
}

// WriteTokenTarget serializes and writes a TokenData to a specific platform secret store target.
func WriteTokenTarget(target, userName string, token *model.TokenData) error {
	if token == nil || !token.IsValid() {
		return ErrInvalidPayload
	}
	payload, err := json.Marshal(token)
	if err != nil {
		return err
	}
	return secretstore.WriteRaw(target, userName, payload)
}

// DeleteTokenTarget deletes a credential entry from the platform secret store.
func DeleteTokenTarget(target string) error {
	return secretstore.DeleteRaw(target)
}

// ReadTokenCandidates reads all valid Antigravity credential candidates in priority order.
func ReadTokenCandidates() ([]TokenCandidate, error) {
	h := activeKeyringHooks()

	type slotSpec struct {
		source  TokenSource
		unified bool
		readFn  func() (*model.TokenData, error)
	}

	var specs []slotSpec
	if IsUnifiedKeyringFlagActive() {
		specs = append(specs,
			slotSpec{source: TokenSourceUnifiedKeyring, unified: true, readFn: func() (*model.TokenData, error) { return h.readTarget(h.unifiedTarget) }},
			slotSpec{source: TokenSourceKeyring, unified: false, readFn: func() (*model.TokenData, error) { return h.readTarget(h.target) }},
		)
	} else {
		specs = append(specs,
			slotSpec{source: TokenSourceKeyring, unified: false, readFn: func() (*model.TokenData, error) { return h.readTarget(h.target) }},
			slotSpec{source: TokenSourceUnifiedKeyring, unified: true, readFn: func() (*model.TokenData, error) { return h.readTarget(h.unifiedTarget) }},
		)
	}

	if IsUnifiedFileFallbackFlagActive() {
		specs = append(specs,
			slotSpec{source: TokenSourceUnifiedFileFallback, unified: true, readFn: ReadUnifiedFileFallbackToken},
			slotSpec{source: TokenSourceFileFallback, unified: false, readFn: ReadFileFallbackToken},
		)
	} else {
		specs = append(specs,
			slotSpec{source: TokenSourceFileFallback, unified: false, readFn: ReadFileFallbackToken},
			slotSpec{source: TokenSourceUnifiedFileFallback, unified: true, readFn: ReadUnifiedFileFallbackToken},
		)
	}

	if IsUnifiedCLIFallbackFlagActive() {
		specs = append(specs,
			slotSpec{source: TokenSourceUnifiedCLIFileFallback, unified: true, readFn: ReadUnifiedCLIFileFallbackToken},
			slotSpec{source: TokenSourceCLIFileFallback, unified: false, readFn: ReadCLIFileFallbackToken},
		)
	} else {
		specs = append(specs,
			slotSpec{source: TokenSourceCLIFileFallback, unified: false, readFn: ReadCLIFileFallbackToken},
			slotSpec{source: TokenSourceUnifiedCLIFileFallback, unified: true, readFn: ReadUnifiedCLIFileFallbackToken},
		)
	}

	candidates := make([]TokenCandidate, 0, len(specs))
	var firstErr error
	for _, spec := range specs {
		tok, err := spec.readFn()
		if err != nil {
			if !errors.Is(err, ErrNotFound) && !isPayloadOrUnmarshalErr(err) && firstErr == nil {
				firstErr = err
			}
			continue
		}
		if tok != nil && tok.IsValid() {
			markTokenSlot(tok, spec.unified)
			candidates = append(candidates, TokenCandidate{Token: tok, Source: spec.source})
		}
	}
	if len(candidates) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, ErrNotFound
	}
	return candidates, nil
}

// ReadToken returns the highest-priority valid Antigravity token.
func ReadToken() (*model.TokenData, error) {
	candidates, err := ReadTokenCandidates()
	if err != nil {
		return nil, err
	}
	return candidates[0].Token, nil
}

func syncCLIFallbackIfApplicable(token *model.TokenData, unified bool, force bool) error {
	cliBase := DefaultCLIFileTokenPath()
	if cliBase == "" {
		return nil
	}
	_, stdErr := os.Stat(cliBase)
	_, uniErr := os.Stat(cliBase + unifiedTokenSuffix)
	_, dirErr := os.Stat(filepath.Dir(cliBase))
	if !force && !hasExplicitCLITokenPathOverride() && stdErr != nil && uniErr != nil && dirErr != nil {
		return nil
	}
	if unified {
		if err := WriteUnifiedCLIFileFallbackToken(token); err != nil {
			return err
		}
		if err := WriteUnifiedFlagFileAt(cliBase + unifiedFlagSuffix); err != nil {
			return err
		}
		_ = DeleteCLIFileFallbackToken()
		return nil
	}
	if err := WriteCLIFileFallbackToken(token); err != nil {
		return err
	}
	_ = DeleteUnifiedFlagFileAt(cliBase + unifiedFlagSuffix)
	_ = DeleteUnifiedCLIFileFallbackToken()
	return nil
}

// WriteToken writes token to the appropriate keyring and/or file-fallback slots.
func WriteToken(token *model.TokenData) error {
	if token == nil || !token.IsValid() {
		return ErrInvalidPayload
	}
	prepared := prepareTokenForSlotWrite(token)
	h := activeKeyringHooks()

	if prepared.Unified {
		err := h.writeTarget(h.unifiedTarget, defaultUnifiedUserName, prepared)
		if errors.Is(err, ErrPayloadTooLarge) {
			if ferr := WriteUnifiedFileFallbackToken(prepared); ferr != nil {
				return ferr
			}
			if base := DefaultFileTokenPath(); base != "" {
				if flerr := WriteUnifiedFlagFileAt(base + unifiedFlagSuffix); flerr != nil {
					return flerr
				}
			}
			if cerr := syncCLIFallbackIfApplicable(prepared, true, true); cerr != nil {
				return cerr
			}
			_ = h.deleteTarget(h.unifiedTarget)
			_ = DeleteUnifiedFlagFileAt(DefaultUnifiedSessionFlagPath())
			// Delete opposite legacy slots
			_ = h.deleteTarget(h.target)
			_ = DeleteFileFallbackToken()
			_ = DeleteCLIFileFallbackToken()
			return nil
		}
		if err != nil {
			return err
		}
		if flerr := WriteUnifiedFlagFileAt(DefaultUnifiedSessionFlagPath()); flerr != nil {
			return flerr
		}
		if base := DefaultFileTokenPath(); base != "" {
			if _, statErr := os.Stat(base + unifiedTokenSuffix); statErr == nil {
				if ferr := WriteUnifiedFileFallbackToken(prepared); ferr != nil {
					return ferr
				}
				if flerr := WriteUnifiedFlagFileAt(base + unifiedFlagSuffix); flerr != nil {
					return flerr
				}
			} else {
				_ = DeleteUnifiedFlagFileAt(base + unifiedFlagSuffix)
			}
		}
		_ = syncCLIFallbackIfApplicable(prepared, true, false)
		// Delete opposite legacy slots
		_ = h.deleteTarget(h.target)
		_ = DeleteFileFallbackToken()
		_ = DeleteCLIFileFallbackToken()
		return nil
	}

	err := h.writeTarget(h.target, defaultUserName, prepared)
	if errors.Is(err, ErrPayloadTooLarge) {
		if ferr := WriteFileFallbackToken(prepared); ferr != nil {
			return ferr
		}
		_ = DeleteAllUnifiedSessionFlags()
		if cerr := syncCLIFallbackIfApplicable(prepared, false, true); cerr != nil {
			return cerr
		}
		_ = h.deleteTarget(h.target)
		// Delete opposite unified slots
		_ = h.deleteTarget(h.unifiedTarget)
		_ = DeleteUnifiedFileFallbackToken()
		_ = DeleteUnifiedCLIFileFallbackToken()
		return nil
	}
	if err != nil {
		return err
	}
	_ = DeleteAllUnifiedSessionFlags()
	if base := DefaultFileTokenPath(); base != "" {
		if _, statErr := os.Stat(base); statErr == nil {
			if ferr := WriteFileFallbackToken(prepared); ferr != nil {
				return ferr
			}
		}
	}
	_ = syncCLIFallbackIfApplicable(prepared, false, false)
	// Delete opposite unified slots
	_ = h.deleteTarget(h.unifiedTarget)
	_ = DeleteUnifiedFileFallbackToken()
	_ = DeleteUnifiedCLIFileFallbackToken()
	return nil
}

// VerifyWrittenSlotConsistency reads back credential slots and confirms sentinel flags,
// absence of opposite-type slots/candidates, and primary token match against expected.
func VerifyWrittenSlotConsistency(expected *model.TokenData) error {
	if expected == nil || !expected.IsValid() {
		return ErrInvalidPayload
	}

	// 1. Verify sentinel flags match expected.Unified
	unifiedFlagActive := IsUnifiedSessionActive()
	if expected.Unified && !unifiedFlagActive {
		return errors.New("expected unified session flag to be active, but none found")
	}
	if !expected.Unified && unifiedFlagActive {
		return errors.New("unexpected unified session flag still active after legacy write")
	}

	// 2. Verify opposite keyring and file-fallback slots are absent
	h := activeKeyringHooks()
	if expected.Unified {
		if tok, err := h.readTarget(h.target); err == nil && tok != nil {
			return errors.New("opposite legacy keyring slot still present after unified write")
		}
		if flagFileExists(DefaultFileTokenPath()) {
			return errors.New("opposite legacy file fallback slot still present after unified write")
		}
		if flagFileExists(DefaultCLIFileTokenPath()) {
			return errors.New("opposite legacy CLI file fallback slot still present after unified write")
		}
	} else {
		if tok, err := h.readTarget(h.unifiedTarget); err == nil && tok != nil {
			return errors.New("opposite unified keyring slot still present after legacy write")
		}
		if base := DefaultFileTokenPath(); base != "" && flagFileExists(base+unifiedTokenSuffix) {
			return errors.New("opposite unified file fallback slot still present after legacy write")
		}
		if cliBase := DefaultCLIFileTokenPath(); cliBase != "" && flagFileExists(cliBase+unifiedTokenSuffix) {
			return errors.New("opposite unified CLI file fallback slot still present after legacy write")
		}
	}

	// 3. Verify ReadTokenCandidates has no opposite-type candidate and active token matches expected
	candidates, err := ReadTokenCandidates()
	if err != nil {
		return fmt.Errorf("failed reading back credential slots: %w", err)
	}
	if len(candidates) == 0 || candidates[0].Token == nil {
		return ErrNotFound
	}
	for _, cand := range candidates {
		if cand.Token == nil {
			continue
		}
		if cand.Token.Unified != expected.Unified {
			return fmt.Errorf("opposite-type credential candidate found in slot %s (unified=%v, expected=%v)", cand.Source, cand.Token.Unified, expected.Unified)
		}
	}

	wantAccess := strings.TrimSpace(expected.AccessToken)
	wantRefresh := strings.TrimSpace(expected.RefreshToken)
	got := candidates[0].Token
	gotAccess := strings.TrimSpace(got.AccessToken)
	gotRefresh := strings.TrimSpace(got.RefreshToken)
	if wantAccess != "" && gotAccess != wantAccess {
		return fmt.Errorf("active credential slot %s access token mismatch", candidates[0].Source)
	}
	if wantRefresh != "" && gotRefresh != wantRefresh {
		return fmt.Errorf("active credential slot %s refresh token mismatch", candidates[0].Source)
	}
	return nil
}
