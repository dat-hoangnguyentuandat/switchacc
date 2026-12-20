package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/model"
)

const (
	DefaultOAuthClientID        = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	DefaultUnifiedOAuthClientID = "884354919052-36trc1jjb3tguiac32ov6cod268c5blh.apps.googleusercontent.com"
	DefaultOAuthAuthURL         = "https://accounts.google.com/o/oauth2/auth"
	DefaultOAuthTokenURL        = "https://oauth2.googleapis.com/token"
	DefaultOAuthUserInfoURL     = "https://www.googleapis.com/oauth2/v2/userinfo"

	defaultOAuthUserAgent     = "vscode/1.X.X (Antigravity/4.3.0)"
	defaultUnifiedOAuthScopes = "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile https://www.googleapis.com/auth/cclog https://www.googleapis.com/auth/experimentsandconfigs"
	maxOAuthTransientRetries  = 2
	oauthRetryBaseBackoff     = 300 * time.Millisecond
)

// Injected at build time via -ldflags or resolved from environment variables.
var (
	DefaultOAuthClientSecret        = ""
	DefaultUnifiedOAuthClientSecret = ""
)

func resolveOAuthClientSecret() string {
	if s := strings.TrimSpace(DefaultOAuthClientSecret); s != "" {
		return s
	}
	return strings.TrimSpace(os.Getenv("SWITCHACC_OAUTH_CLIENT_SECRET"))
}

func resolveUnifiedOAuthClientSecret() string {
	if s := strings.TrimSpace(DefaultUnifiedOAuthClientSecret); s != "" {
		return s
	}
	return strings.TrimSpace(os.Getenv("SWITCHACC_UNIFIED_OAUTH_CLIENT_SECRET"))
}

var (
	ErrNoRefreshToken      = errors.New("no refresh token")
	ErrRefreshTokenRevoked = errors.New("auth terminal error: refresh token is revoked")
	ErrUnifiedScopeRefused = errors.New("unified oauth scope refused")
)

// OAuthRefresher refreshes OAuth access tokens from a refresh token.
type OAuthRefresher interface {
	RefreshToken(ctx context.Context, refreshToken string) (*TokenRefreshResult, error)
}

// TokenRefreshResult holds the decoded OAuth2 token endpoint response.
type TokenRefreshResult struct {
	AccessToken  string    `json:"access_token"`
	ExpiresIn    int       `json:"expires_in"`
	TokenType    string    `json:"token_type"`
	Scope        string    `json:"scope,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry"`
}

// GoogleOAuthRefresher refreshes Google OAuth2 tokens against Google's token endpoint.
type GoogleOAuthRefresher struct {
	clientID     string
	clientSecret string
	tokenURL     string
	httpClient   *http.Client
}

// NewGoogleOAuthRefresher creates a GoogleOAuthRefresher with default Antigravity OAuth credentials.
func NewGoogleOAuthRefresher(clientID, clientSecret, tokenURL string, httpClient *http.Client) *GoogleOAuthRefresher {
	if strings.TrimSpace(clientID) == "" {
		clientID = DefaultOAuthClientID
	}
	if strings.TrimSpace(clientSecret) == "" {
		clientSecret = resolveOAuthClientSecret()
	}
	if strings.TrimSpace(tokenURL) == "" {
		tokenURL = DefaultOAuthTokenURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &GoogleOAuthRefresher{
		clientID:     clientID,
		clientSecret: clientSecret,
		tokenURL:     tokenURL,
		httpClient:   httpClient,
	}
}

func isUnifiedScopeRefusal(statusCode int, body string) bool {
	if statusCode != http.StatusBadRequest && statusCode != http.StatusUnauthorized && statusCode != http.StatusForbidden {
		return false
	}
	lower := strings.ToLower(body)
	return strings.Contains(lower, "invalid_client") ||
		strings.Contains(lower, "unauthorized_client") ||
		strings.Contains(lower, "invalid_scope") ||
		strings.Contains(lower, "insufficient_scope_authorize") ||
		strings.Contains(lower, "access_not_configured") ||
		strings.Contains(lower, "admin_policy_enforced") ||
		strings.Contains(lower, "restricted_client")
}

func waitOAuthBackoff(ctx context.Context, attempt int) error {
	delay := oauthRetryBaseBackoff * time.Duration(attempt+1)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *GoogleOAuthRefresher) refreshWithParams(ctx context.Context, clientID, clientSecret, refreshToken, scope string) (*TokenRefreshResult, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, ErrNoRefreshToken
	}
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("refresh_token", refreshToken)
	form.Set("grant_type", "refresh_token")
	if strings.TrimSpace(scope) != "" {
		form.Set("scope", strings.TrimSpace(scope))
	}
	encodedForm := form.Encode()

	tokenURL := r.tokenURL
	if strings.TrimSpace(tokenURL) == "" {
		tokenURL = DefaultOAuthTokenURL
	}
	httpClient := r.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}

	var lastErr error
	for attempt := 0; attempt <= maxOAuthTransientRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(encodedForm))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", defaultOAuthUserAgent)

		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			if attempt < maxOAuthTransientRetries && ctx.Err() == nil {
				if berr := waitOAuthBackoff(ctx, attempt); berr != nil {
					return nil, berr
				}
				continue
			}
			return nil, err
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt < maxOAuthTransientRetries && ctx.Err() == nil {
				if berr := waitOAuthBackoff(ctx, attempt); berr != nil {
					return nil, berr
				}
				continue
			}
			return nil, readErr
		}

		if resp.StatusCode >= 500 && resp.StatusCode <= 599 {
			lastErr = fmt.Errorf("oauth refresh returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
			if attempt < maxOAuthTransientRetries && ctx.Err() == nil {
				if berr := waitOAuthBackoff(ctx, attempt); berr != nil {
					return nil, berr
				}
				continue
			}
			return nil, lastErr
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			bodyStr := strings.TrimSpace(string(bodyBytes))
			if strings.Contains(strings.ToLower(bodyStr), "invalid_grant") {
				return nil, fmt.Errorf("%w: %s", ErrRefreshTokenRevoked, bodyStr)
			}
			if isUnifiedScopeRefusal(resp.StatusCode, bodyStr) {
				return nil, fmt.Errorf("%w: %s", ErrUnifiedScopeRefused, bodyStr)
			}
			return nil, fmt.Errorf("oauth refresh returned HTTP %d: %s", resp.StatusCode, bodyStr)
		}

		var res TokenRefreshResult
		if err := json.Unmarshal(bodyBytes, &res); err != nil {
			return nil, err
		}
		if strings.TrimSpace(res.AccessToken) == "" {
			return nil, errors.New("oauth response missing access_token")
		}
		if res.ExpiresIn > 0 {
			res.Expiry = time.Now().UTC().Add(time.Duration(res.ExpiresIn) * time.Second)
		} else {
			res.Expiry = time.Now().UTC().Add(55 * time.Minute)
		}
		if strings.TrimSpace(res.TokenType) == "" {
			res.TokenType = "Bearer"
		}
		return &res, nil
	}
	return nil, lastErr
}

// RefreshToken refreshes a standard Antigravity OAuth refresh token.
func (r *GoogleOAuthRefresher) RefreshToken(ctx context.Context, refreshToken string) (*TokenRefreshResult, error) {
	return r.refreshWithParams(ctx, r.clientID, r.clientSecret, refreshToken, "")
}

// RefreshUnifiedToken refreshes a unified Antigravity OAuth token, falling back between unified and standard client IDs.
func (r *GoogleOAuthRefresher) RefreshUnifiedToken(ctx context.Context, refreshToken string) (*TokenRefreshResult, error) {
	res, err := r.refreshWithParams(ctx, DefaultUnifiedOAuthClientID, resolveUnifiedOAuthClientSecret(), refreshToken, defaultUnifiedOAuthScopes)
	if err == nil {
		return res, nil
	}
	if errors.Is(err, ErrUnifiedScopeRefused) {
		return r.refreshWithParams(ctx, DefaultOAuthClientID, resolveOAuthClientSecret(), refreshToken, "")
	}
	return nil, err
}

// RefreshTokenForData refreshes token using the appropriate standard or unified OAuth client.
func RefreshTokenForData(ctx context.Context, refresher OAuthRefresher, token *model.TokenData) (*TokenRefreshResult, error) {
	if token == nil || strings.TrimSpace(token.RefreshToken) == "" {
		return nil, ErrNoRefreshToken
	}
	if refresher == nil {
		refresher = NewGoogleOAuthRefresher(DefaultOAuthClientID, resolveOAuthClientSecret(), DefaultOAuthTokenURL, nil)
	}
	if token.Unified {
		if gr, ok := refresher.(*GoogleOAuthRefresher); ok {
			return gr.RefreshUnifiedToken(ctx, token.RefreshToken)
		}
	}
	return refresher.RefreshToken(ctx, token.RefreshToken)
}

// EnsureFreshToken refreshes token in place if it needs refresh within the refresh margin.
func EnsureFreshToken(ctx context.Context, refresher OAuthRefresher, token *model.TokenData) (bool, error) {
	if token == nil {
		return false, errors.New("token data is nil")
	}
	if !token.NeedsRefresh(time.Now()) {
		return false, nil
	}
	if strings.TrimSpace(token.RefreshToken) == "" {
		return false, ErrNoRefreshToken
	}
	res, err := RefreshTokenForData(ctx, refresher, token)
	if err != nil {
		return false, err
	}
	token.UpdateTokens(res.AccessToken, res.RefreshToken, res.IDToken, res.Expiry)
	if res.TokenType != "" {
		token.TokenType = res.TokenType
	}
	return true, nil
}

// FetchGoogleUserInfoEmail queries Google's userinfo endpoint to resolve the account email for accessToken.
func FetchGoogleUserInfoEmail(ctx context.Context, accessToken string) (string, error) {
	return fetchGoogleUserInfoEmailFromURL(ctx, DefaultOAuthUserInfoURL, accessToken, nil)
}

func fetchGoogleUserInfoEmailFromURL(ctx context.Context, userInfoURL, accessToken string, httpClient *http.Client) (string, error) {
	if strings.TrimSpace(accessToken) == "" {
		return "", errors.New("empty access_token")
	}
	if strings.TrimSpace(userInfoURL) == "" {
		userInfoURL = DefaultOAuthUserInfoURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed creating userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", defaultOAuthUserAgent)

	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", fmt.Errorf("failed reading userinfo response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("userinfo returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	email := strings.ToLower(strings.TrimSpace(payload.Email))
	if email == "" {
		return "", errors.New("userinfo response missing email")
	}
	return email, nil
}
