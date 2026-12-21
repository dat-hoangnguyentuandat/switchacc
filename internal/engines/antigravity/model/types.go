package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const tokenRefreshMargin = 15 * time.Minute

// AccountState represents the UI/lifecycle state of an Antigravity account.
type AccountState string

const (
	AccountStateActive     AccountState = "active"
	AccountStateReady      AccountState = "ready"
	AccountStateDiscovered AccountState = "discovered"
	AccountStateNeedsLogin AccountState = "needs_login"
	AccountStateOffline    AccountState = "offline"
)

// TokenData stores OAuth credential tokens and Cloud Code metadata for an Antigravity account.
type TokenData struct {
	AccessToken  string          `json:"access_token,omitempty"`
	RefreshToken string          `json:"refresh_token,omitempty"`
	IDToken      string          `json:"id_token,omitempty"`
	IDTokenEmail string          `json:"id_token_email,omitempty"`
	Email        string          `json:"email,omitempty"`
	TokenType    string          `json:"token_type,omitempty"`
	Expiry       time.Time       `json:"expiry,omitempty"`
	AuthMethod   string          `json:"auth_method,omitempty"`
	ProjectID    string          `json:"project_id,omitempty"`
	IsGcpTos     *bool           `json:"is_gcp_tos,omitempty"`
	Unified      bool            `json:"unified,omitempty"`
	WriterID     string          `json:"writer_id,omitempty"`
	RawPayload   json.RawMessage `json:"-"`
}

type nestedTokenPayload struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	Expiry       string `json:"expiry"`
}

type fullCredentialEnvelope struct {
	Token        *nestedTokenPayload `json:"token,omitempty"`
	AccessToken  string              `json:"access_token,omitempty"`
	RefreshToken string              `json:"refresh_token,omitempty"`
	TokenType    string              `json:"token_type,omitempty"`
	Expiry       any                 `json:"expiry,omitempty"`
	IDToken      json.RawMessage     `json:"id_token,omitempty"`
	IDTokenEmail json.RawMessage     `json:"id_token_email,omitempty"`
	Email        json.RawMessage     `json:"email,omitempty"`
	AuthMethod   string              `json:"auth_method,omitempty"`
	ProjectID    string              `json:"project_id,omitempty"`
	IsGcpTos     *bool               `json:"is_gcp_tos,omitempty"`
	Unified      bool                `json:"unified,omitempty"`
	WriterID     string              `json:"writer_id,omitempty"`
}

// GenerateWriterID creates a unique writer identifier for cross-process slot consistency checks.
func GenerateWriterID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("switchacc-%016x", time.Now().UnixNano())
	}
	return "switchacc-" + hex.EncodeToString(buf[:])
}

// SanitizeCloudCodeProjectID normalizes a Cloud Code project ID, rejecting placeholder values.
func SanitizeCloudCodeProjectID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "null") || strings.EqualFold(trimmed, "undefined") {
		return ""
	}
	return trimmed
}

func parseFlexibleExpiry(v any) time.Time {
	switch val := v.(type) {
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return time.Time{}
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
			if parsed, err := time.Parse(layout, s); err == nil {
				return parsed
			}
		}
	case float64:
		if val > 1e12 {
			return time.UnixMilli(int64(val)).UTC()
		}
		if val > 0 {
			return time.Unix(int64(val), 0).UTC()
		}
	case int64:
		if val > 1e12 {
			return time.UnixMilli(val).UTC()
		}
		if val > 0 {
			return time.Unix(val, 0).UTC()
		}
	}
	return time.Time{}
}

func decodeRawStringField(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

// UnmarshalJSON decodes both flat and nested Antigravity credential JSON payloads.
func (t *TokenData) UnmarshalJSON(data []byte) error {
	var env fullCredentialEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}

	out := TokenData{
		AccessToken:  env.AccessToken,
		RefreshToken: env.RefreshToken,
		TokenType:    env.TokenType,
		IDToken:      decodeRawStringField(env.IDToken),
		IDTokenEmail: decodeRawStringField(env.IDTokenEmail),
		Email:        decodeRawStringField(env.Email),
		AuthMethod:   strings.TrimSpace(env.AuthMethod),
		ProjectID:    SanitizeCloudCodeProjectID(env.ProjectID),
		IsGcpTos:     env.IsGcpTos,
		Unified:      env.Unified,
		WriterID:     strings.TrimSpace(env.WriterID),
	}

	if env.Expiry != nil {
		out.Expiry = parseFlexibleExpiry(env.Expiry)
	}
	if env.Token != nil {
		if strings.TrimSpace(out.AccessToken) == "" {
			out.AccessToken = env.Token.AccessToken
		}
		if strings.TrimSpace(out.RefreshToken) == "" {
			out.RefreshToken = env.Token.RefreshToken
		}
		if strings.TrimSpace(out.TokenType) == "" {
			out.TokenType = env.Token.TokenType
		}
		if out.Expiry.IsZero() && strings.TrimSpace(env.Token.Expiry) != "" {
			out.Expiry = parseFlexibleExpiry(env.Token.Expiry)
		}
	}

	rawCopy := make([]byte, len(data))
	copy(rawCopy, data)
	out.RawPayload = json.RawMessage(rawCopy)

	*t = out
	return nil
}

// MarshalJSON encodes TokenData while preserving any unknown fields in RawPayload when available.
func (t *TokenData) MarshalJSON() ([]byte, error) {
	if t == nil {
		return []byte("null"), nil
	}

	var base map[string]any
	if len(t.RawPayload) > 0 {
		_ = json.Unmarshal(t.RawPayload, &base)
	}
	if base == nil {
		base = make(map[string]any)
	}

	tokenType := strings.TrimSpace(t.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}

	nested := map[string]any{
		"access_token":  t.AccessToken,
		"refresh_token": t.RefreshToken,
		"token_type":    tokenType,
	}
	if !t.Expiry.IsZero() {
		nested["expiry"] = t.Expiry.UTC().Format(time.RFC3339Nano)
	}
	base["token"] = nested
	base["access_token"] = t.AccessToken
	base["refresh_token"] = t.RefreshToken
	base["token_type"] = tokenType
	if !t.Expiry.IsZero() {
		base["expiry"] = t.Expiry.UTC().Format(time.RFC3339Nano)
	} else {
		delete(base, "expiry")
	}

	if t.IDToken != "" {
		base["id_token"] = t.IDToken
	}
	if t.IDTokenEmail != "" {
		base["id_token_email"] = t.IDTokenEmail
	}
	if t.Email != "" {
		base["email"] = t.Email
	}
	if t.AuthMethod != "" {
		base["auth_method"] = t.AuthMethod
	}
	if pid := SanitizeCloudCodeProjectID(t.ProjectID); pid != "" {
		base["project_id"] = pid
	} else {
		delete(base, "project_id")
	}
	if t.IsGcpTos != nil {
		base["is_gcp_tos"] = *t.IsGcpTos
	}
	if t.Unified {
		base["unified"] = true
	} else {
		delete(base, "unified")
	}
	if t.WriterID != "" {
		base["writer_id"] = t.WriterID
	} else {
		delete(base, "writer_id")
	}

	return json.Marshal(base)
}

// NeedsRefresh reports whether the access token is empty or expires within 15 minutes of now.
func (t *TokenData) NeedsRefresh(now time.Time) bool {
	if t == nil {
		return false
	}
	if strings.TrimSpace(t.AccessToken) == "" {
		return true
	}
	if t.Expiry.IsZero() {
		return true
	}
	return !t.Expiry.After(now.Add(tokenRefreshMargin))
}

// UpdateCloudCodeContext updates ProjectID and IsGcpTos if changed, returning true on mutation.
func (t *TokenData) UpdateCloudCodeContext(projectID string, isGcpTos *bool) bool {
	if t == nil {
		return false
	}
	changed := false
	sanitized := SanitizeCloudCodeProjectID(projectID)
	if sanitized != "" && sanitized != t.ProjectID {
		t.ProjectID = sanitized
		changed = true
	}
	if isGcpTos != nil {
		if t.IsGcpTos == nil || *t.IsGcpTos != *isGcpTos {
			v := *isGcpTos
			t.IsGcpTos = &v
			changed = true
		}
	}
	return changed
}

// SameSession compares the credential snapshot, excluding quota and project metadata.
func (t *TokenData) SameSession(other *TokenData) bool {
	if t == nil || other == nil {
		return t == other
	}
	return t.Unified == other.Unified && t.AccessToken == other.AccessToken &&
		t.RefreshToken == other.RefreshToken && t.IDToken == other.IDToken && t.Expiry.Equal(other.Expiry)
}

// IsValid reports whether at least one of access_token or refresh_token is non-empty.
func (t *TokenData) IsValid() bool {
	if t == nil {
		return false
	}
	return strings.TrimSpace(t.AccessToken) != "" || strings.TrimSpace(t.RefreshToken) != ""
}

// UpdateTokens applies newly refreshed token values in place.
func (t *TokenData) UpdateTokens(accessToken, refreshToken, idToken string, expiry time.Time) {
	if t == nil {
		return
	}
	if accessToken != "" {
		t.AccessToken = accessToken
	}
	if refreshToken != "" {
		t.RefreshToken = refreshToken
	}
	if idToken != "" {
		t.IDToken = idToken
	}
	if !expiry.IsZero() {
		t.Expiry = expiry
	}
}
