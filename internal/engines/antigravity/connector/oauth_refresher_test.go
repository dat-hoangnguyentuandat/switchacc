package connector

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"switchacc/internal/engines/antigravity/model"
)

func TestUnifiedOAuthRefresh(t *testing.T) {
	const identity = "openid https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile"
	const full = identity + " https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/cclog https://www.googleapis.com/auth/experimentsandconfigs https://www.googleapis.com/auth/aicode"
	cfg := DefaultGoogleOAuthConfig(true)
	if cfg.ClientID != DefaultUnifiedOAuthClientID || strings.Join(cfg.Scopes, " ") != "https://www.googleapis.com/auth/flexible-api openid https://www.googleapis.com/auth/userinfo.email" {
		t.Fatal("unexpected Unified login scopes")
	}
	for _, tc := range []struct {
		first, second string
		calls         int
	}{
		{"", "", 1},
		{"insufficient_scope_authorize", "", 2},
		{"access_not_configured", "", 2},
		{"admin_policy_enforced", "", 2},
		{"restricted_client", "", 2},
		{"restricted_client", "unauthorized_client", 2},
		{"restricted_client", "invalid_grant", 3},
		{"restricted_client", "restricted_client", 2},
		{"unauthorized_client", "", 1},
		{"invalid_client", "", 1},
		{"invalid_scope", "", 1},
		{"invalid_grant", "invalid_grant", 2},
	} {
		t.Run(tc.first+"_"+tc.second, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				code, scope := tc.first, full
				if calls > 1 && tc.first != "invalid_grant" {
					code, scope = tc.second, identity
				}
				if r.Method != "POST" || r.PostFormValue("client_id") != cfg.ClientID || r.PostFormValue("client_secret") != cfg.ClientSecret ||
					r.PostFormValue("refresh_token") != "saved" || r.PostFormValue("grant_type") != "refresh_token" || r.PostFormValue("scope") != scope {
					t.Errorf("unexpected client, token or scopes on attempt %d", calls)
				}
				if code != "" {
					w.WriteHeader(400)
					fmt.Fprintf(w, `{"error":%q}`, code)
					return
				}
				fmt.Fprint(w, `{"access_token":"fresh","expires_in":3600}`)
			}))
			defer server.Close()
			tok := &model.TokenData{RefreshToken: "saved", Unified: true}
			ok, err := EnsureFreshToken(context.Background(), NewGoogleOAuthRefresher("", "", server.URL, server.Client()), tok)
			if calls != tc.calls || tok.RefreshToken != "saved" || !tok.Unified {
				t.Fatalf("unexpected attempts or token mutation: %d", calls)
			}
			last := tc.first
			if tc.calls >= 2 {
				last = tc.second
			}
			if last == "" {
				if err != nil || !ok || tok.AccessToken != "fresh" {
					t.Fatalf("refresh failed: %v", err)
				}
			} else if err == nil || ok || tok.AccessToken != "" || !strings.Contains(err.Error(), tc.first) || !strings.Contains(err.Error(), last) || errors.Is(err, ErrRefreshTokenRevoked) != (last == "invalid_grant") {
				t.Fatalf("incorrect error or token mutation: %v", err)
			}
		})
	}
}

func TestStandardRefreshDoesNotRequestUnifiedScopes(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("client_id") != "standard" || r.PostForm.Has("scope") {
			t.Error("unexpected standard refresh parameters")
		}
		fmt.Fprint(w, `{"access_token":"fresh","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer s.Close()
	tok := &model.TokenData{RefreshToken: "saved"}
	ok, err := EnsureFreshToken(context.Background(), NewGoogleOAuthRefresher("standard", "test", s.URL, s.Client()), tok)
	if !ok || err != nil || tok.RefreshToken != "rotated" {
		t.Fatalf("standard refresh failed: %v", err)
	}
}
