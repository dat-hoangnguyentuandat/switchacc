package manager

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
)

func TestReauthenticateDisabledAccountAndColdSwitch(t *testing.T) {
	m, _ := newTestManager(t)
	const email = "flow@example.com"
	m.chromeProfiles[email] = t.TempDir()
	m.desktopRunningFn = func(context.Context) bool { return false }
	m.clientFinder = func(context.Context) (*connector.Client, error) { return nil, errors.New("offline") }
	if err := m.store.SaveAccount(email, &model.TokenData{Email: email, AccessToken: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := m.store.SetAccountStatus(email, "off"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			if r.Header.Get("Authorization") != "Bearer fresh" {
				t.Error("old token")
			}
			fmt.Fprint(w, `{"email":"flow@example.com"}`)
			return
		}
		switch r.PostFormValue("grant_type") {
		case "authorization_code":
			if r.PostFormValue("code_verifier") == "" {
				t.Error("no verifier")
			}
			fmt.Fprint(w, `{"access_token":"initial","refresh_token":"grant"}`)
		case "refresh_token":
			fmt.Fprint(w, `{"access_token":"fresh","expires_in":3600}`)
		default:
			t.Error("unknown request")
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.oauthSessionStarter = func(ctx context.Context, want string) (connector.OAuthPendingSession, error) {
		cfg := connector.DefaultGoogleOAuthConfig(true)
		cfg.AuthURL = srv.URL + "/auth"
		cfg.TokenURL = srv.URL + "/token"
		cfg.UserInfoURL = srv.URL + "/user"
		cfg.SuccessRedirectURL = ""
		cfg.ClientID = "mock"
		cfg.ClientSecret = "mock"
		cfg.HTTPClient = srv.Client()
		return connector.StartGoogleOAuthSession(ctx, cfg, want)
	}
	m.browserOpener = func(_, auth string) error {
		u, e := url.Parse(auth)
		if e != nil {
			t.Fatal(e)
		}
		q := u.Query()
		for k, v := range map[string]string{"code_challenge_method": "S256", "access_type": "offline", "prompt": "consent", "login_hint": email} {
			if q.Get(k) != v {
				t.Errorf("bad %s", k)
			}
		}
		if q.Get("state") == "" || q.Get("code_challenge") == "" {
			t.Fatal("missing challenge/state")
		}
		resp, e := http.Get(q.Get("redirect_uri") + "?code=synthetic&state=" + url.QueryEscape(q.Get("state")))
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		return nil
	}
	res, e := m.AuthenticateAccountViaOAuth(ctx, email, nil)
	if e != nil {
		t.Fatal(e)
	}
	st, e := m.store.GetAccountStatus(email)
	if e != nil {
		t.Fatal(e)
	}
	cached, known := m.lookupResolvedTokenEmail(res.Token)
	stored, err := m.store.GetAccount(email)
	if err != nil || st != "on" || res.Token.WriterID == "" || stored.WriterID != res.Token.WriterID || !known || cached != email {
		t.Fatalf("unexpected login state: status=%s writer=%t cached=%t err=%v", st, res.Token.WriterID != "", known, err)
	}
	wrote, verified := false, false
	m.wincredWriter = func(tok *model.TokenData) error {
		wrote = tok.AccessToken == "fresh" && tok.RefreshToken == "grant" && tok.Unified
		return nil
	}
	m.wincredVerifier = func(tok *model.TokenData) error { verified = wrote; return nil }
	out, e := m.SwitchAccountWithOptions(ctx, email, SwitchOptions{TimelineDir: t.TempDir(), SkipContinuation: true})
	if e != nil || !out.Success || out.HotSwapped || !verified {
		t.Fatalf("cold switch failed %v", e)
	}
	t.Log("cold switch: read refreshed grant, wrote and verified")
}
