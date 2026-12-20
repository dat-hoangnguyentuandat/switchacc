package webui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	cxmgr "switchacc/internal/engines/codex/manager"
	cxstore "switchacc/internal/engines/codex/store"
)

type stubCodexOAuthManager struct {
	attempt     *cxmgr.OAuthAttempt
	cancelCalls atomic.Int32
}

func (s *stubCodexOAuthManager) BeginLogin(ctx context.Context, mode, expectedEmail, expectedAccountID string) (*cxmgr.OAuthAttempt, error) {
	return s.attempt, nil
}
func (s *stubCodexOAuthManager) CancelActiveLogin() error {
	s.cancelCalls.Add(1)
	return nil
}
func (s *stubCodexOAuthManager) Close() error                       { return nil }
func (s *stubCodexOAuthManager) GetActiveAttempt() *cxmgr.OAuthAttempt { return s.attempt }
func (s *stubCodexOAuthManager) IsAttemptActive() bool              { return s.attempt != nil }
func (s *stubCodexOAuthManager) RetrySave(ctx context.Context, attemptID string) error {
	return nil
}

func makeTestJWT(email string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload, _ := json.Marshal(map[string]any{"email": email})
	body := base64.RawURLEncoding.EncodeToString(payload)
	return hdr + "." + body + ".sig"
}

func TestHandleCodexOAuth_SubscribesAndCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Create an attempt with a pre-published AuthURL? OAuthAttempt.publish is unexported,
	// so test the cancel path and immediate completion path cleanly.
	attempt := &cxmgr.OAuthAttempt{
		AttemptID: "att-1",
		DoneChan:  make(chan cxmgr.LoginResult, 1),
	}
	stub := &stubCodexOAuthManager{attempt: attempt}
	b := &Backend{
		ctx:         ctx,
		cancel:      cancel,
		oauthStatus: map[string]OAuthStatusDTO{},
		cxOAuth:     stub,
	}

	// Send immediate completion so handleCodexOAuth returns without waiting 15s
	attempt.DoneChan <- cxmgr.LoginResult{
		AttemptID: "att-1",
		Email:     "codex-user@example.com",
		Stage:     "committed",
	}

	req := httptest.NewRequest(http.MethodPost, "/api/codex/oauth", nil)
	rec := httptest.NewRecorder()
	b.handleCodexOAuth(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify POST /api/oauth/status?platform=codex invokes CancelActiveLogin()
	cancelReq := httptest.NewRequest(http.MethodPost, "/api/oauth/status?platform=codex", nil)
	cancelRec := httptest.NewRecorder()
	b.handleOAuthStatus(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cancel, got %d", cancelRec.Code)
	}
	if stub.cancelCalls.Load() != 1 {
		t.Fatalf("expected CancelActiveLogin called once, got %d", stub.cancelCalls.Load())
	}
	if st := b.oauthStatus["codex"]; st.Status != "idle" {
		t.Fatalf("expected oauth status idle after cancel, got %+v", st)
	}
}

func TestHandleCodexImport_RawAuthJSONAndEmailExtraction(t *testing.T) {
	dir := t.TempDir()
	st, err := cxstore.NewAccountStore(dir)
	if err != nil {
		t.Fatalf("NewAccountStore: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &Backend{
		ctx:     ctx,
		cancel:  cancel,
		cxStore: st,
	}

	rawAuth := map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"access_token":  "acc-tok",
			"refresh_token": "ref-tok",
			"id_token":      makeTestJWT("realuser@example.com"),
			"account_id":    "acct-123",
		},
	}
	rawAuthBytes, _ := json.Marshal(rawAuth)
	bodyBytes, _ := json.Marshal(map[string]string{"rawJson": string(rawAuthBytes)})

	req := httptest.NewRequest(http.MethodPost, "/api/codex/import", bytes.NewReader(bodyBytes))
	rec := httptest.NewRecorder()
	b.handleCodexImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 importing raw auth.json, got %d: %s", rec.Code, rec.Body.String())
	}

	acc, err := st.GetAccount("realuser@example.com")
	if err != nil || acc == nil {
		t.Fatalf("expected saved account realuser@example.com, err=%v", err)
	}
	if strings.Contains(acc.Email, "@imported.local") {
		t.Fatalf("must not fabricate @imported.local email, got %s", acc.Email)
	}

	// Invalid JSON without valid auth must fail cleanly (no fabricated @imported.local)
	badBody, _ := json.Marshal(map[string]string{"rawJson": `{"auth_mode":"chatgpt","tokens":{}}`})
	badReq := httptest.NewRequest(http.MethodPost, "/api/codex/import", bytes.NewReader(badBody))
	badRec := httptest.NewRecorder()
	b.handleCodexImport(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid auth_data, got %d: %s", badRec.Code, badRec.Body.String())
	}
	_ = time.Second
}
