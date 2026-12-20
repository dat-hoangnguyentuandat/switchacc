package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"switchacc/internal/engines/codex/connector"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
)

const (
	DefaultResetCreditsEndpoint = "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits"
	resetCreditsTTL             = 2 * time.Minute
)

type ResetCredit struct {
	ID        string  `json:"id"`
	ResetType string  `json:"reset_type"`
	Status    string  `json:"status"`
	Title     string  `json:"title"`
	ExpiresAt *string `json:"expires_at"`
	Supported *bool   `json:"is_supported_by_plan"`
}

type ResetCreditsData struct {
	Available  *int          `json:"available_count"`
	Credits    []ResetCredit `json:"credits"`
	AccountID  string        `json:"account_id"`
	Generation string        `json:"generation"`
	FetchedAt  time.Time     `json:"fetched_at"`
	ErrorCode  string        `json:"error_code,omitempty"`
	Pending    bool          `json:"pending,omitempty"`
	Verified   bool          `json:"-"`
}

type ResetConsumeResult struct {
	Code         string `json:"code"`
	WindowsReset *int   `json:"windows_reset"`
	Uncertain    bool   `json:"-"`
}

func (r *ResetCreditsData) Clone() *ResetCreditsData {
	if r == nil {
		return nil
	}
	cp := *r
	if r.Available != nil {
		v := *r.Available
		cp.Available = &v
	}
	if len(r.Credits) > 0 {
		cp.Credits = make([]ResetCredit, len(r.Credits))
		for i, c := range r.Credits {
			cc := c
			if c.ExpiresAt != nil {
				s := *c.ExpiresAt
				cc.ExpiresAt = &s
			}
			if c.Supported != nil {
				b := *c.Supported
				cc.Supported = &b
			}
			cp.Credits[i] = cc
		}
	}
	return &cp
}

func (r *ResetCreditsData) Fresh(now time.Time) bool {
	if r == nil || r.FetchedAt.IsZero() {
		return false
	}
	if now.Before(r.FetchedAt) {
		return true
	}
	return now.Sub(r.FetchedAt) <= resetCreditsTTL
}

func (r *ResetCreditsData) Selected(now time.Time) (ResetCredit, bool) {
	if r == nil || len(r.Credits) == 0 {
		return ResetCredit{}, false
	}
	type candidate struct {
		credit ResetCredit
		exp    time.Time
		hasExp bool
	}
	var cands []candidate
	for _, c := range r.Credits {
		if c.ResetType != "" && !strings.EqualFold(c.ResetType, "codex_rate_limits") {
			continue
		}
		if c.Status != "" && !strings.EqualFold(c.Status, "available") {
			continue
		}
		if c.Supported != nil && !*c.Supported {
			continue
		}
		cand := candidate{credit: c}
		if c.ExpiresAt != nil && strings.TrimSpace(*c.ExpiresAt) != "" {
			if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*c.ExpiresAt)); err == nil {
				if !t.After(now) {
					continue
				}
				cand.exp = t
				cand.hasExp = true
			}
		}
		cands = append(cands, cand)
	}
	if len(cands) == 0 {
		return ResetCredit{}, false
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].hasExp != cands[j].hasExp {
			return cands[i].hasExp
		}
		if cands[i].hasExp && !cands[i].exp.Equal(cands[j].exp) {
			return cands[i].exp.Before(cands[j].exp)
		}
		return cands[i].credit.ID < cands[j].credit.ID
	})
	return cands[0].credit, true
}

func (c *quotaClient) resetIdentity(email string) (*model.CodexAccountEnvelope, *model.CodexTokens, string, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return nil, nil, "", &QuotaError{Code: "account_unavailable"}
	}
	if c.store == nil {
		return nil, nil, "", &QuotaError{Code: "store_unavailable"}
	}
	acc, err := c.store.GetAccount(norm)
	if err != nil {
		return nil, nil, "", &QuotaError{Code: "account_unavailable"}
	}
	if strings.EqualFold(acc.Status, "off") {
		return nil, nil, "", &QuotaError{Code: "account_disabled"}
	}
	toks, err := acc.GetTokens()
	if err != nil || !toks.IsValid() {
		return nil, nil, "", &QuotaError{Code: "auth_required"}
	}
	gen := acc.Generation
	if gen == "" {
		gen = model.CredentialGeneration(acc.AuthData)
	}
	return acc, toks, gen, nil
}

func (c *quotaClient) resetCreditsEndpoint() string {
	ep := strings.TrimSpace(c.endpoint)
	if strings.HasSuffix(ep, "/usage") {
		return strings.TrimSuffix(ep, "/usage") + "/rate-limit-reset-credits"
	}
	return DefaultResetCreditsEndpoint
}

func (c *quotaClient) FetchResetCredits(ctx context.Context, email string) (*ResetCreditsData, error) {
	acc, toks, gen, err := c.resetIdentity(email)
	if err != nil {
		return nil, err
	}
	ep := c.resetCreditsEndpoint()
	body, hdr, status, reqErr := c.resetRequest(ctx, http.MethodGet, ep, toks.AccessToken, toks.AccountID, nil)
	if reqErr != nil {
		return nil, resetHTTPError(0, nil, reqErr, c.nowFunc().UTC())
	}
	if status == http.StatusUnauthorized && c.refresher != nil {
		updatedRaw, rErr := c.refresher.RefreshToken(ctx, acc.AuthData)
		if rErr != nil {
			if errors.Is(rErr, connector.ErrAuthTerminal) {
				return nil, &QuotaError{Code: "auth_required", Status: status}
			}
			return nil, &QuotaError{Code: "network_error"}
		}
		updated := acc.Clone()
		updated.AuthData = updatedRaw
		updated.Generation = model.CredentialGeneration(updatedRaw)
		if err := c.store.SaveAccount(acc.Email, updated); err != nil {
			if errors.Is(err, store.ErrIdentityConflict) {
				return nil, &QuotaError{Code: "identity_mismatch"}
			}
			return nil, &QuotaError{Code: "credential_save_failed"}
		}
		toks, err = updated.GetTokens()
		if err != nil {
			return nil, &QuotaError{Code: "auth_required"}
		}
		gen = updated.Generation
		body, hdr, status, reqErr = c.resetRequest(ctx, http.MethodGet, ep, toks.AccessToken, toks.AccountID, nil)
		if reqErr != nil {
			return nil, resetHTTPError(0, nil, reqErr, c.nowFunc().UTC())
		}
	}
	if status != http.StatusOK {
		return nil, resetHTTPError(status, hdr, nil, c.nowFunc().UTC())
	}
	var out ResetCreditsData
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, &QuotaError{Code: "invalid_response", Status: status}
	}
	out.AccountID = toks.AccountID
	out.Generation = gen
	out.FetchedAt = c.nowFunc().UTC()
	out.Verified = true
	return &out, nil
}

func (c *quotaClient) ConsumeResetCredit(ctx context.Context, email string, credits *ResetCreditsData, creditID, requestID string) (ResetConsumeResult, error) {
	_, toks, gen, err := c.resetIdentity(email)
	if err != nil {
		return ResetConsumeResult{}, err
	}
	if credits == nil || !credits.Fresh(c.nowFunc().UTC()) {
		return ResetConsumeResult{}, &QuotaError{Code: "credit_unavailable"}
	}
	if credits.AccountID != "" && toks.AccountID != "" && credits.AccountID != toks.AccountID {
		return ResetConsumeResult{}, &QuotaError{Code: "account_changed"}
	}
	if credits.Generation != "" && gen != "" && credits.Generation != gen {
		return ResetConsumeResult{}, &QuotaError{Code: "account_changed"}
	}
	if strings.TrimSpace(creditID) == "" {
		sel, ok := credits.Selected(c.nowFunc().UTC())
		if !ok {
			return ResetConsumeResult{}, &QuotaError{Code: "credit_unavailable"}
		}
		creditID = sel.ID
	}

	payload, err := json.Marshal(map[string]any{
		"credit_id":         creditID,
		"redeem_request_id": requestID,
	})
	if err != nil {
		return ResetConsumeResult{}, err
	}

	ep := c.resetCreditsEndpoint() + "/consume"
	body, hdr, status, reqErr := c.resetRequest(ctx, http.MethodPost, ep, toks.AccessToken, toks.AccountID, payload)
	if reqErr != nil {
		if errors.Is(reqErr, context.Canceled) || errors.Is(reqErr, context.DeadlineExceeded) {
			return ResetConsumeResult{Uncertain: true}, &QuotaError{Code: "request_canceled"}
		}
		return ResetConsumeResult{Uncertain: true}, resetHTTPError(0, nil, reqErr, c.nowFunc().UTC())
	}
	if status != http.StatusOK {
		return ResetConsumeResult{Uncertain: status >= 500}, resetHTTPError(status, hdr, nil, c.nowFunc().UTC())
	}
	var out ResetConsumeResult
	if err := json.Unmarshal(body, &out); err != nil {
		return ResetConsumeResult{Uncertain: true}, &QuotaError{Code: "invalid_response", Status: status}
	}
	return out, nil
}

func resetHTTPError(status int, hdr http.Header, reqErr error, now time.Time) error {
	if reqErr != nil {
		return &QuotaError{Code: "network_error"}
	}
	switch status {
	case http.StatusUnauthorized:
		return &QuotaError{Code: "auth_required", Status: status}
	case http.StatusForbidden:
		return &QuotaError{Code: "access_denied", Status: status}
	case http.StatusTooManyRequests:
		var ra string
		if hdr != nil {
			ra = hdr.Get("Retry-After")
		}
		return &QuotaError{Code: "rate_limited", Status: status, RetryAt: parseRetryAfter(ra, now)}
	default:
		return &QuotaError{Code: "http_error", Status: status}
	}
}

func (c *quotaClient) resetRequest(ctx context.Context, method, endpoint, accessToken, accountID string, body []byte) ([]byte, http.Header, int, error) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if strings.TrimSpace(accountID) != "" {
		req.Header.Set("ChatGPT-Account-Id", strings.TrimSpace(accountID))
	}
	req.Header.Set("User-Agent", defaultCodexUserAgent)
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, resp.Header, resp.StatusCode, err
	}
	return respBody, resp.Header, resp.StatusCode, nil
}
