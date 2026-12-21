package manager

import (
	"context"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/store"
	"switchacc/internal/engines/antigravity/wincred"
	"testing"
	"time"
)

func TestCapturePreservesStoredSession(t *testing.T) {
	const email = "alice@example.com"
	for _, c := range []struct {
		identity, refresh string
		lifetime          time.Duration
	}{
		{"bob@example.com", "other", 2 * time.Hour},
		{email, "", 2 * time.Hour},
		{email, "stale", 30 * time.Minute},
		{email, "expired", -time.Hour},
	} {
		st, e := store.NewAccountStore(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		m := &AccountManager{store: st}
		if e := st.SaveAccount(email, &model.TokenData{Email: email, Unified: true, AccessToken: "recent", RefreshToken: "new", Expiry: time.Now().Add(time.Hour)}); e != nil {
			t.Fatal(e)
		}
		cand := wincred.TokenCandidate{Token: &model.TokenData{Email: c.identity, Unified: true, AccessToken: "older", RefreshToken: c.refresh, Expiry: time.Now().Add(c.lifetime)}}
		changed, e := m.captureSessionWithCandidates(context.Background(), email, []wincred.TokenCandidate{cand})
		if e != nil {
			t.Fatal(e)
		}
		got, e := st.GetAccount(email)
		if e != nil {
			t.Fatal(e)
		}
		if changed || got.RefreshToken != "new" || got.AccessToken != "recent" {
			t.Errorf("unexpected capture for %+v", c)
		}
	}
}

func TestMatchingCredentialRejectsConflictingIDToken(t *testing.T) {
	const email = "alice@example.com"
	tok := &model.TokenData{Email: email, AccessToken: "other", IDToken: "hdr.eyJlbWFpbCI6ImJvYkBleGFtcGxlLmNvbSJ9.sig"}
	if _, ok := selectMatchingCredential([]wincred.TokenCandidate{{Token: tok}}, email); ok {
		t.Fatal("conflicting ID token was accepted")
	}
}
