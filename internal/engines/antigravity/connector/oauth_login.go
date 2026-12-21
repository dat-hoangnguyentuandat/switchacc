package connector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/model"
)

var ErrOAuthIdentityMismatch = errors.New("oauth identity mismatch")

// OAuthIdentityMismatchError is returned when the authenticated Google account does not match the expected email.
type OAuthIdentityMismatchError struct {
	ExpectedEmail string
	ActualEmail   string
}

func (e *OAuthIdentityMismatchError) Error() string {
	return fmt.Sprintf("oauth identity mismatch: expected %s, got %s", e.ExpectedEmail, e.ActualEmail)
}

func (e *OAuthIdentityMismatchError) Unwrap() error {
	return ErrOAuthIdentityMismatch
}

// OAuthLoginResult holds the verified email and OAuth TokenData from an interactive login.
type OAuthLoginResult struct {
	Email string
	Token *model.TokenData
}

type oauthCallbackOutcome struct {
	code string
	err  error
}

// GoogleOAuthConfig configures an interactive Google OAuth2 PKCE login session.
type GoogleOAuthConfig struct {
	ClientID           string
	ClientSecret       string
	AuthURL            string
	TokenURL           string
	UserInfoURL        string
	SuccessRedirectURL string
	Scopes             []string
	HTTPClient         *http.Client
	Unified            bool
}

// DefaultGoogleOAuthConfig returns the default Antigravity OAuth2 login configuration.
func DefaultGoogleOAuthConfig(unified bool) GoogleOAuthConfig {
	scopes := defaultUnifiedOAuthScopes
	clientID := DefaultOAuthClientID
	clientSecret := resolveOAuthClientSecret()
	if unified {
		scopes = "https://www.googleapis.com/auth/flexible-api openid https://www.googleapis.com/auth/userinfo.email"
		clientID = DefaultUnifiedOAuthClientID
		clientSecret = resolveUnifiedOAuthClientSecret()
	}
	return GoogleOAuthConfig{
		ClientID:           clientID,
		ClientSecret:       clientSecret,
		AuthURL:            DefaultOAuthAuthURL,
		TokenURL:           DefaultOAuthTokenURL,
		UserInfoURL:        DefaultOAuthUserInfoURL,
		SuccessRedirectURL: "https://antigravity.google/auth-success?app=antigravity",
		Scopes:             strings.Fields(scopes),
		Unified:            unified,
	}
}

// OAuthPendingSession is the interface for an in-flight interactive OAuth login session.
type OAuthPendingSession interface {
	AuthURL() string
	Wait(ctx context.Context) (*OAuthLoginResult, error)
	Close() error
}

// GoogleOAuthSession manages a local loopback HTTP callback server for interactive OAuth login.
type GoogleOAuthSession struct {
	authURL       string
	redirectURI   string
	codeVerifier  string
	expectedEmail string
	cfg           GoogleOAuthConfig
	httpClient    *http.Client
	parentCtx     context.Context
	ln4           net.Listener
	ln6           net.Listener
	server        *http.Server
	deliverOnce   sync.Once
	resultCh      chan oauthCallbackOutcome
	closeOnce     sync.Once
	closedCh      chan struct{}
}

func generatePKCEPair() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func generateOAuthState() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed generating OAuth state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func extractEmailFromIDToken(idToken string) string {
	parts := strings.Split(strings.TrimSpace(idToken), ".")
	if len(parts) < 2 {
		return ""
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(claims.Email))
}

// StartGoogleOAuthSession starts a local loopback callback listener and returns an active GoogleOAuthSession.
func StartGoogleOAuthSession(ctx context.Context, cfg GoogleOAuthConfig, expectedEmail string) (*GoogleOAuthSession, error) {
	if strings.TrimSpace(cfg.ClientID) == "" {
		cfg = DefaultGoogleOAuthConfig(cfg.Unified)
	}
	if strings.TrimSpace(cfg.AuthURL) == "" {
		cfg.AuthURL = DefaultOAuthAuthURL
	}
	if strings.TrimSpace(cfg.TokenURL) == "" {
		cfg.TokenURL = DefaultOAuthTokenURL
	}
	if strings.TrimSpace(cfg.UserInfoURL) == "" {
		cfg.UserInfoURL = DefaultOAuthUserInfoURL
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}

	verifier, challenge, err := generatePKCEPair()
	if err != nil {
		return nil, err
	}
	state, err := generateOAuthState()
	if err != nil {
		return nil, err
	}

	ln4, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln4.Addr().(*net.TCPAddr).Port
	ln6, _ := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port))

	redirectURI := fmt.Sprintf("http://localhost:%d/auth/callback", port)
	q := url.Values{}
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(cfg.Scopes, " "))
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if trimmedEmail := strings.TrimSpace(expectedEmail); trimmedEmail != "" {
		q.Set("login_hint", trimmedEmail)
	}

	sess := &GoogleOAuthSession{
		authURL:       cfg.AuthURL + "?" + q.Encode(),
		redirectURI:   redirectURI,
		codeVerifier:  verifier,
		expectedEmail: strings.ToLower(strings.TrimSpace(expectedEmail)),
		cfg:           cfg,
		httpClient:    httpClient,
		parentCtx:     ctx,
		ln4:           ln4,
		ln6:           ln6,
		resultCh:      make(chan oauthCallbackOutcome, 1),
		closedCh:      make(chan struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/auth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		query := r.URL.Query()
		if errParam := strings.TrimSpace(query.Get("error")); errParam != "" {
			errDesc := strings.TrimSpace(query.Get("error_description"))
			sess.deliverOnce.Do(func() {
				sess.resultCh <- oauthCallbackOutcome{err: fmt.Errorf("oauth error: %s %s", errParam, errDesc)}
			})
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body><h3>Authentication failed. You may close this tab.</h3></body></html>"))
			return
		}
		if query.Get("state") != state {
			sess.deliverOnce.Do(func() {
				sess.resultCh <- oauthCallbackOutcome{err: errors.New("oauth state mismatch")}
			})
			http.Error(w, "state mismatch", http.StatusBadRequest)
			return
		}
		code := strings.TrimSpace(query.Get("code"))
		if code == "" {
			sess.deliverOnce.Do(func() {
				sess.resultCh <- oauthCallbackOutcome{err: errors.New("missing authorization code")}
			})
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		sess.deliverOnce.Do(func() {
			sess.resultCh <- oauthCallbackOutcome{code: code}
		})
		if strings.TrimSpace(cfg.SuccessRedirectURL) != "" {
			http.Redirect(w, r, cfg.SuccessRedirectURL, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body><h3>Login complete! You may close this tab and return to switchacc.</h3></body></html>"))
	})

	sess.server = &http.Server{Handler: mux}
	go func() { _ = sess.server.Serve(ln4) }()
	if ln6 != nil {
		go func() { _ = sess.server.Serve(ln6) }()
	}
	return sess, nil
}

// AuthURL returns the browser authorization URL for this OAuth session.
func (s *GoogleOAuthSession) AuthURL() string {
	if s == nil {
		return ""
	}
	return s.authURL
}

// Close shuts down the local loopback callback server.
func (s *GoogleOAuthSession) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		close(s.closedCh)
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if s.server != nil {
			_ = s.server.Shutdown(shutCtx)
		}
		if s.ln4 != nil {
			_ = s.ln4.Close()
		}
		if s.ln6 != nil {
			_ = s.ln6.Close()
		}
	})
	return nil
}

// Wait blocks until the OAuth callback completes, ctx is canceled, or the session is closed.
func (s *GoogleOAuthSession) Wait(ctx context.Context) (*OAuthLoginResult, error) {
	defer s.Close()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.closedCh:
		return nil, context.Canceled
	case outcome := <-s.resultCh:
		if outcome.err != nil {
			return nil, outcome.err
		}
		return s.exchangeAndVerify(ctx, outcome.code)
	}
}

func (s *GoogleOAuthSession) exchangeAndVerify(ctx context.Context, code string) (*OAuthLoginResult, error) {
	form := url.Values{}
	form.Set("client_id", s.cfg.ClientID)
	form.Set("client_secret", s.cfg.ClientSecret)
	form.Set("code", code)
	form.Set("code_verifier", s.codeVerifier)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", s.redirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("oauth token exchange returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tokenResp TokenRefreshResult
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tokenResp.AccessToken) == "" {
		return nil, errors.New("oauth response missing access_token")
	}

	if strings.TrimSpace(tokenResp.RefreshToken) == "" {
		return nil, ErrNoRefreshToken
	}
	if tokenResp.ExpiresIn <= 0 {
		tokenResp.ExpiresIn = 3600
	}
	expiry := time.Now().UTC().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
	if s.cfg.Unified {
		// Check the offline grant before replacing a previously working account.
		r := NewGoogleOAuthRefresher(s.cfg.ClientID, s.cfg.ClientSecret, s.cfg.TokenURL, s.httpClient)
		fresh, err := r.refreshUnified(ctx, s.cfg.ClientID, s.cfg.ClientSecret, tokenResp.RefreshToken)
		if err != nil {
			return nil, fmt.Errorf("initial unified refresh: %w", err)
		}
		tokenResp.AccessToken, expiry = fresh.AccessToken, fresh.Expiry
		if strings.TrimSpace(fresh.RefreshToken) != "" {
			tokenResp.RefreshToken = fresh.RefreshToken
		}
		if strings.TrimSpace(fresh.IDToken) != "" {
			tokenResp.IDToken = fresh.IDToken
		}
		tokenResp.TokenType = fresh.TokenType
	}

	email := extractEmailFromIDToken(tokenResp.IDToken)
	if email == "" {
		fetched, ferr := fetchGoogleUserInfoEmailFromURL(ctx, s.cfg.UserInfoURL, tokenResp.AccessToken, s.httpClient)
		if ferr != nil {
			return nil, ferr
		}
		email = fetched
	}

	if s.expectedEmail != "" && !strings.EqualFold(s.expectedEmail, email) {
		return nil, &OAuthIdentityMismatchError{
			ExpectedEmail: s.expectedEmail,
			ActualEmail:   email,
		}
	}

	tok := &model.TokenData{
		AccessToken:  tokenResp.AccessToken,
		RefreshToken: tokenResp.RefreshToken,
		IDToken:      tokenResp.IDToken,
		IDTokenEmail: email,
		Email:        email,
		TokenType:    tokenResp.TokenType,
		Expiry:       expiry,
		AuthMethod:   "oauth",
		Unified:      s.cfg.Unified,
		WriterID:     model.GenerateWriterID(),
	}
	if strings.TrimSpace(tok.TokenType) == "" {
		tok.TokenType = "Bearer"
	}
	return &OAuthLoginResult{
		Email: email,
		Token: tok,
	}, nil
}
