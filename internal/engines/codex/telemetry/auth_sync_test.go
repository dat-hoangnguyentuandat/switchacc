package telemetry

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
	"sync/atomic"
	"testing"
	"time"
)

func syncAuth(iat int64) json.RawMessage {
	claims := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":"test@example.invalid","iat":%d,"exp":%d}`, iat, iat+3600)))
	jwt := "e30." + claims + ".fake"
	raw, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]string{"id_token": jwt, "access_token": jwt, "refresh_token": fmt.Sprint(iat), "account_id": "account-test"}})
	return raw
}
func TestQuotaUsesNewerLiveCredential(t *testing.T) {
	st, err := store.NewAccountStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const email = "test@example.invalid"
	old := syncAuth(time.Now().Add(-24 * time.Hour).Unix())
	fresh := syncAuth(time.Now().Unix())
	if err := st.SaveAccount(email, &model.CodexAccountEnvelope{AuthData: old}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "auth.json")
	os.WriteFile(path, fresh, 0600)
	var freshAuth model.CodexAuthJson
	json.Unmarshal(fresh, &freshAuth)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+freshAuth.Tokens.AccessToken {
			t.Error("old credential sent")
		}
		fmt.Fprint(w, `{"plan_type":"pro","account_id":"account-test"}`)
	}))
	defer srv.Close()
	c := NewQuotaClientWithOptions(srv.URL, srv.Client(), st, nil, nil)
	c.SetActiveAuthPath(path)
	if _, err := c.FetchQuota(context.Background(), email); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetAccount(email)
	if model.CredentialGeneration(got.AuthData) != model.CredentialGeneration(fresh) {
		t.Fatal("fresh session not saved")
	}
	if err := st.MergeActiveCredential(email, &model.CodexAccountEnvelope{AuthData: old}); err != nil {
		t.Fatal(err)
	}
	got, _ = st.GetAccount(email)
	if model.CredentialGeneration(got.AuthData) != model.CredentialGeneration(fresh) {
		t.Fatal("old session overwrote new login")
	}
}

type authTestClient struct {
	fetch func(context.Context, string) (*CodexQuotaData, error)
}

func (c authTestClient) FetchQuota(ctx context.Context, email string) (*CodexQuotaData, error) {
	return c.fetch(ctx, email)
}
func TestReauthSupersedesOldQuotaError(t *testing.T) {
	st, _ := store.NewAccountStore(t.TempDir())
	const email = "test@example.invalid"
	st.SaveAccount(email, &model.CodexAccountEnvelope{AuthData: syncAuth(100)})
	cache := NewQuotaCache()
	client := authTestClient{fetch: func(context.Context, string) (*CodexQuotaData, error) {
		st.SaveAccount(email, &model.CodexAccountEnvelope{AuthData: syncAuth(200)})
		return nil, &QuotaError{Code: "auth_required"}
	}}
	pool := NewTelemetryPool(client, cache, st, time.Millisecond)
	result, _ := pool.fetchSingleAccount(context.Background(), email)
	if result.Reason != "credential_changed" {
		t.Fatalf("%+v", result)
	}
	if _, ok := cache.Get(email); ok {
		t.Fatal("stale auth error persisted")
	}
}

type queueTestExecutor struct {
	n                      atomic.Int32
	entered, release, done chan struct{}
}

func (e *queueTestExecutor) Run(ctx context.Context, r RefreshRequest, _ func(RefreshProgress)) RefreshResult {
	if e.n.Add(1) == 1 {
		close(e.entered)
		select {
		case <-e.release:
		case <-ctx.Done():
		}
	}
	if r.Source == RefreshSourceManualSingle {
		close(e.done)
	}
	return RefreshResult{Request: r}
}
func TestLoginRefreshQueuedWhileBatchBusy(t *testing.T) {
	e := &queueTestExecutor{entered: make(chan struct{}), release: make(chan struct{}), done: make(chan struct{})}
	c := NewRefreshCoordinator(e, CoordinatorOptions{Interval: time.Hour})
	c.Start(context.Background())
	defer c.Stop()
	c.RequestBatch(RefreshSourceManual)
	<-e.entered
	receipt := c.RequestSingle("test@example.invalid")
	if !receipt.Accepted || receipt.Reason != "queued" {
		close(e.release)
		t.Fatalf("%+v", receipt)
	}
	close(e.release)
	select {
	case <-e.done:
	case <-time.After(2 * time.Second):
		t.Fatal("login refresh lost")
	}
}
func TestUnrelatedLiveIdentityIsNotImported(t *testing.T) {
	st, _ := store.NewAccountStore(t.TempDir())
	raw := syncAuth(time.Now().Unix())
	st.SaveAccount("test@example.invalid", &model.CodexAccountEnvelope{AuthData: raw})
	var a map[string]any
	json.Unmarshal(raw, &a)
	a["tokens"].(map[string]any)["account_id"] = "another-account"
	different, _ := json.Marshal(a)
	path := filepath.Join(t.TempDir(), "auth.json")
	os.WriteFile(path, different, 0600)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"plan_type":"pro"}`) }))
	defer srv.Close()
	c := NewQuotaClientWithOptions(srv.URL, srv.Client(), st, nil, nil)
	c.SetActiveAuthPath(path)
	_, err := c.FetchQuota(context.Background(), "test@example.invalid")
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	got, _ := st.GetAccount("test@example.invalid")
	if model.CredentialGeneration(got.AuthData) != model.CredentialGeneration(raw) {
		t.Fatal("different account imported")
	}
}
