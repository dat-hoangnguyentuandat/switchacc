package manager

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/wincred"
)

func normalizeIdentity(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func credentialEmail(tok *model.TokenData) string {
	if tok == nil {
		return ""
	}
	if e := normalizeIdentity(tok.Email); e != "" {
		return e
	}
	if e := normalizeIdentity(tok.IDTokenEmail); e != "" {
		return e
	}
	if parts := strings.Split(strings.TrimSpace(tok.IDToken), "."); len(parts) >= 2 {
		if b, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			var claims struct {
				Email string `json:"email"`
			}
			if json.Unmarshal(b, &claims) == nil {
				if e := normalizeIdentity(claims.Email); e != "" {
					return e
				}
			}
		}
	}
	return ""
}

func hasStoreRecordOnDisk(m *AccountManager, email string) bool {
	if m == nil || m.store == nil || normalizeIdentity(email) == "" {
		return false
	}
	return m.store.HasAccount(email)
}

func withInjectedIdentity(tok *model.TokenData, email string) *model.TokenData {
	if tok == nil {
		return nil
	}
	cp := *tok
	if norm := normalizeIdentity(email); norm != "" {
		cp.Email = norm
	}
	return &cp
}

func tokenFingerprint(tok *model.TokenData) string {
	if tok == nil {
		return ""
	}
	key := strings.TrimSpace(tok.RefreshToken)
	if key == "" {
		key = strings.TrimSpace(tok.AccessToken)
	}
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

func (m *AccountManager) lookupResolvedTokenEmail(tok *model.TokenData) (string, bool) {
	fp := tokenFingerprint(tok)
	if fp == "" {
		return "", false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	email, ok := m.resolvedTokenEmails[fp]
	return email, ok
}

func (m *AccountManager) rememberResolvedTokenEmail(tok *model.TokenData, email string) {
	fp := tokenFingerprint(tok)
	norm := normalizeIdentity(email)
	if fp == "" || norm == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.resolvedTokenEmails[fp]; !exists {
		m.resolvedTokenOrder = append(m.resolvedTokenOrder, fp)
		if len(m.resolvedTokenOrder) > 64 {
			oldest := m.resolvedTokenOrder[0]
			m.resolvedTokenOrder = m.resolvedTokenOrder[1:]
			delete(m.resolvedTokenEmails, oldest)
		}
	}
	m.resolvedTokenEmails[fp] = norm
}

func (m *AccountManager) hasPendingUnauthCards() bool {
	if m.discoveredStore == nil {
		return false
	}
	recs, err := m.discoveredStore.ListDiscoveredRecords()
	if err != nil {
		return false
	}
	for _, rec := range recs {
		if rec.Added && !hasStoreRecordOnDisk(m, rec.Email) {
			return true
		}
	}
	return false
}

func (m *AccountManager) fallbackConflictsWithCandidate(fallbackEmail string, cands []wincred.TokenCandidate) bool {
	norm := normalizeIdentity(fallbackEmail)
	if norm == "" {
		return false
	}
	for _, c := range cands {
		if ce := credentialEmail(c.Token); ce != "" && ce != norm {
			return true
		}
	}
	return false
}

func (m *AccountManager) enrichCredentialCandidates(ctx context.Context, cands []wincred.TokenCandidate) []wincred.TokenCandidate {
	for i := range cands {
		tok := cands[i].Token
		if tok == nil {
			continue
		}
		if credentialEmail(tok) != "" {
			continue
		}
		if cached, ok := m.lookupResolvedTokenEmail(tok); ok {
			cands[i].Token = withInjectedIdentity(tok, cached)
			continue
		}
		if m.store != nil {
			if found, ok := m.store.FindEmailByToken(tok); ok {
				cands[i].Token = withInjectedIdentity(tok, found)
				m.rememberResolvedTokenEmail(tok, found)
				continue
			}
		}
		if m.userInfoFetcher != nil && strings.TrimSpace(tok.AccessToken) != "" {
			if email, err := m.userInfoFetcher(ctx, tok.AccessToken); err == nil && normalizeIdentity(email) != "" {
				cands[i].Token = withInjectedIdentity(tok, email)
				m.rememberResolvedTokenEmail(tok, email)
			}
		}
	}
	return cands
}

func selectMatchingCredential(cands []wincred.TokenCandidate, targetEmail string) (*wincred.TokenCandidate, bool) {
	want := normalizeIdentity(targetEmail)
	if len(cands) == 0 {
		return nil, false
	}
	if want != "" {
		for i := range cands {
			if credentialEmail(cands[i].Token) == want {
				return &cands[i], true
			}
		}
	}
	return &cands[0], true
}

func (m *AccountManager) readCredentialCandidates() ([]wincred.TokenCandidate, error) {
	if m.wincredCandidatesReader != nil {
		return m.wincredCandidatesReader()
	}
	if m.wincredReader != nil {
		tok, err := m.wincredReader()
		if err != nil {
			return nil, err
		}
		return []wincred.TokenCandidate{{Token: tok, Source: wincred.TokenSourceKeyring}}, nil
	}
	return wincred.ReadTokenCandidates()
}

func (m *AccountManager) probeLiveIdentity(ctx context.Context) (email string, serverInfo *connector.ServerInfo, lsRunning bool) {
	info, err := connector.DiscoverLanguageServerContext(ctx)
	if err != nil || info == nil {
		return "", nil, false
	}
	client := connector.NewClient(info)
	if m.clientFinder != nil {
		if c, cerr := m.clientFinder(ctx); cerr == nil && c != nil {
			client = c
		}
	}
	if us, uerr := client.GetUserStatus(ctx); uerr == nil && us != nil && normalizeIdentity(us.Email) != "" {
		return normalizeIdentity(us.Email), info, true
	}
	return "", info, true
}

func (m *AccountManager) readFallbackLoginInfo() string {
	if m.reloader != nil {
		return normalizeIdentity(m.reloader.ReadAppStorageLastLogin())
	}
	return ""
}

func (m *AccountManager) shouldSkipStaleAppStorageFallback(email string, cands []wincred.TokenCandidate) bool {
	return m.fallbackConflictsWithCandidate(email, cands)
}

func (m *AccountManager) isAccountAuthorizedForAutoCapture(email string) bool {
	norm := normalizeIdentity(email)
	if norm == "" {
		return false
	}
	if m.isDeletedOffline(norm) {
		return false
	}
	return true
}

func credentialErrorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, wincred.ErrNotFound) {
		return "credential_not_found"
	}
	if errors.Is(err, wincred.ErrInvalidPayload) {
		return "credential_invalid"
	}
	return "credential_read_error"
}

func (m *AccountManager) captureSessionWithCandidates(ctx context.Context, email string, cands []wincred.TokenCandidate) (captured bool, err error) {
	norm := normalizeIdentity(email)
	if norm == "" || !m.isAccountAuthorizedForAutoCapture(norm) {
		return false, nil
	}
	cand, ok := selectMatchingCredential(cands, norm)
	if !ok || cand == nil || cand.Token == nil || !cand.Token.IsValid() {
		return false, nil
	}
	tok := withInjectedIdentity(cand.Token, norm)
	if m.store == nil {
		return false, nil
	}
	// Never overwrite a stored non-unified OAuth token with a unified CLI token;
	// unified CLI tokens cannot query personal tier/quota on loadCodeAssist.
	if tok.Unified {
		if existing, gerr := m.store.GetAccount(norm); gerr == nil && existing != nil && existing.IsValid() && !existing.Unified {
			return false, nil
		}
	}
	changed, serr := m.store.SaveAccountIfChanged(norm, tok)
	if serr != nil {
		return false, serr
	}
	if m.discoveredStore != nil {
		_ = m.discoveredStore.SetDiscoveredAdded(norm, true)
	}
	return changed, nil
}

func (m *AccountManager) resolveIdentityFromProbed(ctx context.Context, probedEmail string, cands []wincred.TokenCandidate) (activeEmail string, source string) {
	if norm := normalizeIdentity(probedEmail); norm != "" {
		return norm, "language_server"
	}
	if len(cands) > 0 {
		if ce := credentialEmail(cands[0].Token); ce != "" {
			return ce, string(cands[0].Source)
		}
	}
	if fb := m.readFallbackLoginInfo(); fb != "" && !m.shouldSkipStaleAppStorageFallback(fb, cands) {
		return fb, "app_storage"
	}
	return "", "none"
}

func (m *AccountManager) captureSessionInternal(ctx context.Context) (string, bool, error) {
	cands, _ := m.readCredentialCandidates()
	cands = m.enrichCredentialCandidates(ctx, cands)
	probed, _, _ := m.probeLiveIdentity(ctx)
	active, _ := m.resolveIdentityFromProbed(ctx, probed, cands)
	if active == "" {
		return "", false, nil
	}
	captured, err := m.captureSessionWithCandidates(ctx, active, cands)
	return active, captured, err
}
