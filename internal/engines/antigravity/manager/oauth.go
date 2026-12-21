package manager

import (
	"context"
	"errors"
	"strings"

	"switchacc/internal/engines/antigravity/connector"
)

// CancelOAuthAttempt cancels any in-flight interactive OAuth login attempt.
func (m *AccountManager) CancelOAuthAttempt() {
	if m == nil {
		return
	}
	m.oauthMu.Lock()
	cancel := m.activeOAuthCancel
	m.activeOAuthCancel = nil
	m.activeOAuthEmail = ""
	m.oauthMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *AccountManager) resolveChromeProfileDir(email string) string {
	norm := normalizeIdentity(email)
	if norm == "" {
		return ""
	}
	m.mu.RLock()
	prof := m.chromeProfiles[norm]
	m.mu.RUnlock()
	if prof != "" {
		return prof
	}
	if accounts, err := m.ScanChromeAccounts(); err == nil {
		for _, acc := range accounts {
			if normalizeIdentity(acc.Email) == norm && strings.TrimSpace(acc.ProfileDir) != "" {
				return strings.TrimSpace(acc.ProfileDir)
			}
		}
	}
	return ""
}

// AuthenticateAccountViaOAuth runs an interactive Google OAuth2 login flow and persists the resulting token.
func (m *AccountManager) AuthenticateAccountViaOAuth(ctx context.Context, expectedEmail string, onAuthURL func(string)) (*connector.OAuthLoginResult, error) {
	if m == nil {
		return nil, errors.New("account manager is nil")
	}
	normExpected := normalizeIdentity(expectedEmail)

	m.CancelOAuthAttempt()
	oauthCtx, cancel := context.WithCancel(ctx)
	m.oauthMu.Lock()
	m.activeOAuthSeq++
	seq := m.activeOAuthSeq
	m.activeOAuthEmail = normExpected
	m.activeOAuthCancel = cancel
	m.oauthMu.Unlock()

	defer func() {
		cancel()
		m.oauthMu.Lock()
		if m.activeOAuthSeq == seq {
			m.activeOAuthCancel = nil
			m.activeOAuthEmail = ""
		}
		m.oauthMu.Unlock()
	}()

	var sess connector.OAuthPendingSession
	var err error
	if m.oauthSessionStarter != nil {
		sess, err = m.oauthSessionStarter(oauthCtx, normExpected)
	} else {
		sess, err = connector.StartGoogleOAuthSession(oauthCtx, connector.DefaultGoogleOAuthConfig(true), normExpected)
	}
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	authURL := sess.AuthURL()
	if onAuthURL != nil {
		onAuthURL(authURL)
	}
	if m.browserOpener != nil && authURL != "" {
		profDir := m.resolveChromeProfileDir(normExpected)
		_ = m.browserOpener(profDir, authURL)
	}

	res, err := sess.Wait(oauthCtx)
	if err != nil {
		return nil, err
	}
	if res == nil || res.Token == nil || normalizeIdentity(res.Email) == "" {
		return nil, errors.New("oauth returned empty identity or token")
	}

	email := normalizeIdentity(res.Email)
	if normExpected != "" && email != normExpected {
		return nil, &connector.OAuthIdentityMismatchError{ExpectedEmail: normExpected, ActualEmail: email}
	}
	err = m.session.mutate(oauthCtx, func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if m.store == nil {
			return errors.New("account store is not initialized")
		}
		if err := m.store.SaveLogin(email, res.Token); err != nil {
			return err
		}
		m.clearDeletedOffline(email)
		m.rememberResolvedTokenEmail(res.Token, email)
		if m.discoveredStore != nil {
			_ = m.discoveredStore.SaveDiscovered(email, true)
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	return res, nil
}
