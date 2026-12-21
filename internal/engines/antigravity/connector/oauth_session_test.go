package connector

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/store"
	"sync/atomic"
	"testing"
	"time"
)

func TestRejectUnusableOfflineGrant(t *testing.T) {
	for _, extra := range []string{"", `,"refresh_token":"mock-refresh"`} {
		var checks atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/email" {
				fmt.Fprint(w, `{"email":"probe@example.com"}`)
				return
			}
			if r.PostFormValue("grant_type") == "refresh_token" {
				checks.Add(1)
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"unauthorized_client"}`)
				return
			}
			fmt.Fprintf(w, `{"access_token":"mock-access","expires_in":3600%s}`, extra)
		}))
		s := GoogleOAuthSession{cfg: GoogleOAuthConfig{Unified: true, TokenURL: srv.URL, UserInfoURL: srv.URL + "/email"}, httpClient: srv.Client()}
		res, err := s.exchangeAndVerify(context.Background(), "dummy")
		srv.Close()
		if err == nil || res != nil {
			t.Fatal("accepted unusable login")
		}
		if extra == "" && (!errors.Is(err, ErrNoRefreshToken) || checks.Load() != 0) {
			t.Fatalf("missing grant: %v", err)
		}
		if extra != "" && (!strings.Contains(err.Error(), "unauthorized_client") || checks.Load() != 1) {
			t.Fatalf("failed refresh: %v", err)
		}
	}
}

func TestUnifiedLoginRefreshBeforeIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/email" {
			if r.Header.Get("Authorization") != "Bearer fresh" {
				t.Error("stale access token used for identity")
			}
			fmt.Fprint(w, `{"email":"test@example.com"}`)
			return
		}
		if r.PostFormValue("client_id") != "configured" || r.PostFormValue("client_secret") != "test" {
			t.Error("changed OAuth client")
		}
		if r.PostFormValue("grant_type") == "authorization_code" {
			fmt.Fprint(w, `{"access_token":"initial","refresh_token":"saved"}`)
			return
		}
		if r.PostFormValue("scope") != defaultUnifiedOAuthScopes || r.PostFormValue("refresh_token") != "saved" {
			t.Error("wrong refresh parameters")
		}
		fmt.Fprint(w, `{"access_token":"fresh","refresh_token":"rotated"}`)
	}))
	defer srv.Close()
	s := GoogleOAuthSession{cfg: GoogleOAuthConfig{Unified: true, ClientID: "configured", ClientSecret: "test", TokenURL: srv.URL, UserInfoURL: srv.URL + "/email"}, httpClient: srv.Client()}
	res, err := s.exchangeAndVerify(context.Background(), "mock")
	if err != nil {
		t.Fatal(err)
	}
	if res.Token.AccessToken != "fresh" || res.Token.RefreshToken != "rotated" || time.Until(res.Token.Expiry) < 59*time.Minute || !res.Token.Unified {
		t.Fatal("initial refresh not applied")
	}
}

func TestSwitchAndQuotaRefreshWindows(t *testing.T) {
	tok := &model.TokenData{AccessToken: "old", RefreshToken: "saved", Expiry: time.Now().Add(10 * time.Minute)}
	if !tok.NeedsRefresh(time.Now()) {
		t.Fatal("quota should refresh within 15 minutes")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := NewGoogleOAuthRefresher("client", "test", "http://127.0.0.1:1", nil)
	if ok, err := EnsureSwitchToken(ctx, r, tok); ok || err != nil {
		t.Fatal("switch refreshed too early")
	}
	tok.Expiry = time.Now().Add(4 * time.Minute)
	if _, err := EnsureSwitchToken(ctx, r, tok); !errors.Is(err, context.Canceled) {
		t.Fatalf("switch did not attempt refresh: %v", err)
	}
}

// Simulate repeated launches after the access token expires. The second refresh
// rotates the grant, while the others omit refresh_token entirely.
func TestUnifiedGrantSurvivesRestartAndRotation(t *testing.T) {
	const email = "test@example.com"
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/email" {
			fmt.Fprint(w, `{"email":"test@example.com"}`)
			return
		}
		if r.PostFormValue("grant_type") == "authorization_code" {
			fmt.Fprint(w, `{"access_token":"initial","refresh_token":"first"}`)
			return
		}
		n := attempts.Add(1)
		expected := "first"
		if n > 3 {
			expected = "rotated"
		}
		if r.PostFormValue("client_id") != "mock-client" || r.PostFormValue("refresh_token") != expected {
			t.Error("session changed across restarts")
		}
		switch n {
		case 2:
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
		case 3:
			fmt.Fprint(w, `{"access_token":"renewed","refresh_token":"rotated"}`)
		default:
			fmt.Fprintf(w, `{"access_token":"access-%d","expires_in":3600}`, n)
		}
	}))
	defer srv.Close()
	session := GoogleOAuthSession{cfg: GoogleOAuthConfig{Unified: true, ClientID: "mock-client", ClientSecret: "mock", TokenURL: srv.URL, UserInfoURL: srv.URL + "/email"}, httpClient: srv.Client()}
	ctx := context.Background()
	res, err := session.exchangeAndVerify(ctx, "dummy")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tok := res.Token
	for range 2 {
		st, err := store.NewAccountStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		tok.Expiry = time.Now().Add(-time.Minute)
		if err = st.SaveAccount(email, tok); err != nil {
			t.Fatal(err)
		}
		reopened, err := store.NewAccountStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		tok, err = reopened.GetAccount(email)
		if err != nil {
			t.Fatal(err)
		}
		r := NewGoogleOAuthRefresher("mock-client", "mock", srv.URL, srv.Client())
		ok, err := EnsureFreshToken(ctx, r, tok)
		if !ok || err != nil || !tok.Unified || tok.RefreshToken != "rotated" || tok.NeedsRefresh(time.Now()) {
			t.Fatalf("failed renewal after restart: %v", err)
		}
	}
	if attempts.Load() != 4 {
		t.Fatalf("attempts=%d", attempts.Load())
	}
}
