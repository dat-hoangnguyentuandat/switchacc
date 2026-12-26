package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type AccountState string

const (
	AccountStateActive   AccountState = "active"
	AccountStateReady    AccountState = "ready"
	AccountStateDisabled AccountState = "disabled"
)

const (
	StatusEnabled  = "enabled"
	StatusDisabled = "disabled"
)

var (
	ErrInvalidJWT    = errors.New("invalid jwt token")
	ErrEmailNotFound = errors.New("email claim not found in jwt")
)

type CodexTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	AccountID    string `json:"account_id"`
}

func (t *CodexTokens) IsValid() bool {
	if t == nil {
		return false
	}
	return strings.TrimSpace(t.AccessToken) != "" || strings.TrimSpace(t.RefreshToken) != ""
}

type CodexAuthJson struct {
	OpenAIAPIKey *string     `json:"OPENAI_API_KEY"`
	AuthMode     string      `json:"auth_mode"`
	LastRefresh  string      `json:"last_refresh"`
	Tokens       CodexTokens `json:"tokens"`
}

type CodexAccountEnvelope struct {
	Email      string          `json:"email"`
	Status     string          `json:"status"`
	PlanType   string          `json:"plan_type"`
	SavedAt    time.Time       `json:"saved_at"`
	AuthData   json.RawMessage `json:"auth_data"`
	CreatedAt  time.Time       `json:"created_at"`
	Revision   uint64          `json:"revision"`
	Generation string          `json:"credential_generation"`
}

func (e *CodexAccountEnvelope) Clone() *CodexAccountEnvelope {
	if e == nil {
		return nil
	}
	cp := *e
	if len(e.AuthData) > 0 {
		cp.AuthData = make(json.RawMessage, len(e.AuthData))
		copy(cp.AuthData, e.AuthData)
	}
	return &cp
}

func (e *CodexAccountEnvelope) GetTokens() (*CodexTokens, error) {
	if e == nil || len(e.AuthData) == 0 {
		return nil, errors.New("empty auth data")
	}
	var auth CodexAuthJson
	if err := json.Unmarshal(e.AuthData, &auth); err != nil {
		return nil, fmt.Errorf("decode auth data: %w", err)
	}
	return &auth.Tokens, nil
}

type CodexJWTClaims struct {
	Email         string `json:"email"`
	Name          string `json:"name"`
	EmailVerified bool   `json:"email_verified"`
	Exp           int64  `json:"exp"`
	Iat           int64  `json:"iat"`
	Iss           string `json:"iss"`
	Sub           string `json:"sub"`
}

func ValidateAuth(raw []byte) (string, string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed[0] != '{' {
		return "", "", errors.New("invalid credential object")
	}
	var auth CodexAuthJson
	if err := json.Unmarshal(raw, &auth); err != nil {
		return "", "", errors.New("invalid credential JSON")
	}
	if auth.AuthMode != "chatgpt" ||
		(auth.OpenAIAPIKey != nil && *auth.OpenAIAPIKey != "") ||
		auth.Tokens.AccessToken == "" ||
		auth.Tokens.RefreshToken == "" ||
		auth.Tokens.AccountID == "" {
		return "", "", errors.New("unsupported or incomplete ChatGPT credential")
	}
	email, err := ExtractEmailFromJWT(auth.Tokens.IDToken)
	if err != nil {
		return "", "", err
	}
	return email, auth.Tokens.AccountID, nil
}

func CredentialGeneration(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err == nil {
		raw = buf.Bytes()
	}
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%x", sum)
}

func ParseJWTClaims(token string) (*CodexJWTClaims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return nil, ErrInvalidJWT
	}
	payload := parts[1]
	switch len(payload) % 4 {
	case 2:
		payload += "=="
	case 3:
		payload += "="
	}
	decoded, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		decoded, err = base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, fmt.Errorf("%w: base64 decode failed: %v", ErrInvalidJWT, err)
		}
	}
	var claims CodexJWTClaims
	if err := json.Unmarshal(decoded, &claims); err != nil {
		return nil, fmt.Errorf("%w: json decode failed: %v", ErrInvalidJWT, err)
	}
	return &claims, nil
}

func ExtractEmailFromJWT(token string) (string, error) {
	claims, err := ParseJWTClaims(token)
	if err != nil {
		return "", err
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if email == "" {
		return "", ErrEmailNotFound
	}
	return email, nil
}

// NewerCredential compares metadata only after callers validate the identity.
func NewerCredential(candidate, current []byte) bool {
	var a, b CodexAuthJson
	if json.Unmarshal(candidate, &a) != nil || json.Unmarshal(current, &b) != nil {
		return false
	}
	ac, ae := ParseJWTClaims(a.Tokens.AccessToken)
	bc, be := ParseJWTClaims(b.Tokens.AccessToken)
	if ae == nil && be == nil {
		if ac.Iat != bc.Iat {
			return ac.Iat > bc.Iat
		}
		if ac.Exp != bc.Exp {
			return ac.Exp > bc.Exp
		}
	}
	at, ae := time.Parse(time.RFC3339Nano, a.LastRefresh)
	bt, be := time.Parse(time.RFC3339Nano, b.LastRefresh)
	return ae == nil && be == nil && at.After(bt)
}
