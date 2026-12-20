package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"switchacc/internal/engines/codex/model"
)

const (
	DefaultOpenAITokenEndpoint = "https://auth.openai.com/oauth/token"
	DefaultOpenAIClientID      = "app_EMoamEEZ73f0CkXaXp7hrann"
)

var (
	ErrAuthTerminal = errors.New("auth terminal error: refresh token is revoked or expired")
	ErrNetworkError = errors.New("network connection error")
)

type AccountErrorSeverity int

const (
	SeverityNone AccountErrorSeverity = iota
	SeverityTransient
	SeverityTerminal
)

type TokenRefresher interface {
	RefreshToken(ctx context.Context, authData json.RawMessage) (json.RawMessage, error)
	ShouldPurge(authData json.RawMessage, now time.Time) (bool, error)
}

type openAITokenRefresher struct {
	endpoint   string
	httpClient *http.Client
	clientID   string
	nowFunc    func() time.Time
}

type openAITokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
}

func NewTokenRefresher() TokenRefresher {
	return NewTokenRefresherWithOptions("", "", nil, nil)
}

func NewTokenRefresherWithOptions(endpoint, clientID string, httpClient *http.Client, nowFunc func() time.Time) TokenRefresher {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		ep = DefaultOpenAITokenEndpoint
	}
	cid := strings.TrimSpace(clientID)
	if cid == "" {
		cid = DefaultOpenAIClientID
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if nowFunc == nil {
		nowFunc = time.Now
	}
	return &openAITokenRefresher{
		endpoint:   ep,
		httpClient: httpClient,
		clientID:   cid,
		nowFunc:    nowFunc,
	}
}

func (r *openAITokenRefresher) ShouldPurge(authData json.RawMessage, now time.Time) (bool, error) {
	trimmed := strings.TrimSpace(string(authData))
	if trimmed == "" {
		return false, errors.New("empty auth data")
	}
	var auth model.CodexAuthJson
	if err := json.Unmarshal(authData, &auth); err != nil {
		return false, fmt.Errorf("unmarshal auth data: %w", err)
	}
	if strings.TrimSpace(auth.Tokens.RefreshToken) == "" {
		return false, errors.New("missing refresh_token")
	}
	if now.IsZero() {
		now = r.nowFunc()
	}
	if strings.TrimSpace(auth.Tokens.AccessToken) == "" {
		return true, nil
	}
	if claims, err := model.ParseJWTClaims(auth.Tokens.AccessToken); err == nil && claims.Exp > 0 {
		expTime := time.Unix(claims.Exp, 0)
		if expTime.Sub(now) <= 5*time.Minute {
			return true, nil
		}
		return false, nil
	}
	if lr := strings.TrimSpace(auth.LastRefresh); lr != "" {
		if parsed, err := time.Parse(time.RFC3339, lr); err == nil {
			return now.Sub(parsed) >= 8*24*time.Hour, nil
		}
	}
	return true, nil
}

func (r *openAITokenRefresher) RefreshToken(ctx context.Context, authData json.RawMessage) (json.RawMessage, error) {
	if len(strings.TrimSpace(string(authData))) == 0 {
		return nil, errors.New("empty auth data")
	}
	var root map[string]any
	if err := json.Unmarshal(authData, &root); err != nil {
		return nil, fmt.Errorf("unmarshal auth data to map: %w", err)
	}
	tokensObj, ok := root["tokens"].(map[string]any)
	if !ok || tokensObj == nil {
		return nil, fmt.Errorf("%w: missing tokens object in auth data", ErrAuthTerminal)
	}
	refreshTok, _ := tokensObj["refresh_token"].(string)
	refreshTok = strings.TrimSpace(refreshTok)
	if refreshTok == "" {
		return nil, fmt.Errorf("%w: missing refresh_token in auth data", ErrAuthTerminal)
	}

	clientID := r.clientID
	if prov, ok := root["oauth_provenance"].(map[string]any); ok && prov != nil {
		if cid, ok := prov["client_id"].(string); ok && strings.TrimSpace(cid) != "" {
			clientID = strings.TrimSpace(cid)
		} else if cid, ok := prov["clientId"].(string); ok && strings.TrimSpace(cid) != "" {
			clientID = strings.TrimSpace(cid)
		}
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshTok)
	form.Set("client_id", clientID)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create refresh request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNetworkError, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: read response body: %v", ErrNetworkError, err)
	}

	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w: openai token refresh failed (HTTP %d): %s", ErrAuthTerminal, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: openai server error (HTTP %d): %s", ErrNetworkError, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: unexpected HTTP status %d: %s", ErrNetworkError, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tokResp openAITokenResponse
	if err := json.Unmarshal(body, &tokResp); err != nil {
		return nil, fmt.Errorf("decode token response JSON: %w", err)
	}
	if strings.TrimSpace(tokResp.AccessToken) == "" {
		return nil, errors.New("empty access_token in openai token response")
	}

	tokensObj["access_token"] = tokResp.AccessToken
	if strings.TrimSpace(tokResp.RefreshToken) != "" {
		tokensObj["refresh_token"] = tokResp.RefreshToken
	}
	if strings.TrimSpace(tokResp.IDToken) != "" {
		tokensObj["id_token"] = tokResp.IDToken
	}
	root["tokens"] = tokensObj
	root["last_refresh"] = r.nowFunc().UTC().Format(time.RFC3339)

	updated, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(updated), nil
}
