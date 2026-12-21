package telemetry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/store"
	"testing"
	"time"
)

func TestFailedPollPreservesNewLogin(t *testing.T) {
	const email = "probe@example.com"
	st, e := store.NewAccountStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	save := func(v string) {
		if e := st.SaveAccount(email, &model.TokenData{Email: email, RefreshToken: v, Unified: true}); e != nil {
			t.Fatal(e)
		}
	}
	save("old")
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"unauthorized_client"}`)
	}))
	defer srv.Close()
	p := NewTelemetryPool(NewQuotaClient(connector.NewGoogleOAuthRefresher("", "", srv.URL, srv.Client())), NewQuotaCache(""), NewStoreAccountSource(st))
	done := make(chan struct{})
	go func() { defer close(done); _, _ = p.PollAccount(context.Background(), email) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("no request")
	}
	save("new")
	close(release)
	<-done
	got, e := st.GetAccount(email)
	if e != nil {
		t.Fatal(e)
	}
	if got.RefreshToken != "new" {
		t.Fatal("late response replaced new login")
	}
}
func TestConcurrentPollsShareOneRefresh(t *testing.T) {
	const email = "probe@example.com"
	st, e := store.NewAccountStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e := st.SaveAccount(email, &model.TokenData{Email: email, RefreshToken: "old", Unified: true}); e != nil {
		t.Fatal(e)
	}
	entered, release := make(chan struct{}, 4), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"unauthorized_client"}`)
	}))
	defer srv.Close()
	p := NewTelemetryPool(NewQuotaClient(connector.NewGoogleOAuthRefresher("", "", srv.URL, srv.Client())), NewQuotaCache(t.TempDir()+"/quota.json"), NewStoreAccountSource(st))
	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func() { defer func() { done <- struct{}{} }(); _, _ = p.PollAll(context.Background()) }()
	}
	count := 0
outer:
	for count < 2 {
		select {
		case <-entered:
			count++
		case <-time.After(time.Second):
			break outer
		}
	}
	close(release)
	<-done
	<-done
	if count != 1 || len(entered) != 0 {
		t.Fatalf("expected 1 refresh, got %d", count+len(entered))
	}
}

func TestLateSuccessfulRefreshCannotReplaceNewSession(t *testing.T) {
	st, err := store.NewAccountStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const email = "test@example.com"
	old := &model.TokenData{RefreshToken: "old"}
	newer := &model.TokenData{RefreshToken: "new"}
	if err := st.SaveAccount(email, newer); err != nil {
		t.Fatal(err)
	}
	err = st.UpdateAccountTelemetryMetadata(email, "", "", nil, old, &model.TokenData{RefreshToken: "rotated-old"})
	if err != store.ErrSessionChanged {
		t.Fatalf("expected stale result rejection, got %v", err)
	}
	got, err := st.GetAccount(email)
	if err != nil || !got.SameSession(newer) {
		t.Fatal("lost new login")
	}
}
