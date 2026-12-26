package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"switchacc/internal/engines/codex/connector"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
	"switchacc/internal/platform/credentialio"
)

const (
	DefaultCodexUsageEndpoint = "https://chatgpt.com/backend-api/wham/usage"
	defaultCodexUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko)"
)

type QuotaClient interface {
	FetchQuota(ctx context.Context, email string) (*CodexQuotaData, error)
}

type AccountQuotaClient interface {
	QuotaClient
	FetchResetCredits(ctx context.Context, email string) (*ResetCreditsData, error)
	ConsumeResetCredit(ctx context.Context, email string, credits *ResetCreditsData, creditID, requestID string) (ResetConsumeResult, error)
}

type quotaClient struct {
	activeAuthPath string
	endpoint       string
	httpClient     *http.Client
	store          store.AccountStore
	refresher      connector.TokenRefresher
	nowFunc        func() time.Time
}

func NewQuotaClient(st store.AccountStore) AccountQuotaClient {
	return NewQuotaClientWithOptions("", nil, st, nil, nil)
}

func NewQuotaClientWithOptions(endpoint string, httpClient *http.Client, st store.AccountStore, refresher connector.TokenRefresher, nowFunc func() time.Time) *quotaClient {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		ep = DefaultCodexUsageEndpoint
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 25 * time.Second}
	}
	if refresher == nil {
		refresher = connector.NewTokenRefresherWithOptions(
			connector.DefaultOpenAITokenEndpoint,
			connector.DefaultOpenAIClientID,
			httpClient,
			nowFunc,
		)
	}
	if nowFunc == nil {
		nowFunc = time.Now
	}
	return &quotaClient{
		endpoint:   ep,
		httpClient: httpClient,
		store:      st,
		refresher:  refresher,
		nowFunc:    nowFunc,
	}
}

func (c *quotaClient) FetchQuota(ctx context.Context, email string) (*CodexQuotaData, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return nil, &QuotaError{Code: "invalid_account"}
	}
	if c.store == nil {
		return nil, &QuotaError{Code: "store_unavailable"}
	}

	now := c.nowFunc().UTC()
	acc, err := c.store.GetAccount(norm)
	if err != nil {
		return nil, &QuotaError{Code: "account_unavailable"}
	}
	if strings.EqualFold(acc.Status, "off") {
		return nil, &QuotaError{Code: "account_disabled"}
	}

	// Only import a newer live session for this same stored identity.
	if c.activeAuthPath != "" {
		if raw, readErr := credentialio.Read(c.activeAuthPath); readErr == nil {
			liveEmail, liveID, valErr := model.ValidateAuth(raw)
			_, storedID, storedErr := model.ValidateAuth(acc.AuthData)
			if valErr == nil && storedErr == nil && strings.EqualFold(liveEmail, norm) && liveID == storedID && model.NewerCredential(raw, acc.AuthData) {
				if mergeErr := c.store.MergeActiveCredential(norm, &model.CodexAccountEnvelope{Email: norm, AuthData: raw}); mergeErr != nil && !errors.Is(mergeErr, store.ErrCASConflict) {
					return nil, &QuotaError{Code: "credential_sync_failed"}
				}
				acc, err = c.store.GetAccount(norm)
				if err != nil {
					return nil, &QuotaError{Code: "account_unavailable"}
				}
			}
		}
	}
	tokens, err := acc.GetTokens()
	if err != nil || !tokens.IsValid() {
		return nil, &QuotaError{Code: "auth_required"}
	}
	gen := acc.Generation
	if gen == "" {
		gen = model.CredentialGeneration(acc.AuthData)
	}

	refreshAndSave := func() (*model.CodexTokens, string, error) {
		updatedRaw, rErr := c.refresher.RefreshToken(ctx, acc.AuthData)
		if rErr != nil {
			if errors.Is(rErr, connector.ErrAuthTerminal) {
				return nil, "", &QuotaError{Code: "auth_required"}
			}
			return nil, "", &QuotaError{Code: "network_error"}
		}
		updated := acc.Clone()
		updated.AuthData = updatedRaw
		updated.Generation = model.CredentialGeneration(updatedRaw)
		if err := c.store.SaveAccount(norm, updated); err != nil {
			if errors.Is(err, store.ErrIdentityConflict) {
				return nil, "", &QuotaError{Code: "identity_mismatch"}
			}
			return nil, "", &QuotaError{Code: "credential_save_failed"}
		}
		acc = updated
		newToks, err := acc.GetTokens()
		if err != nil || !newToks.IsValid() {
			return nil, "", &QuotaError{Code: "auth_required"}
		}
		return newToks, acc.Generation, nil
	}

	if should, err := c.refresher.ShouldPurge(acc.AuthData, now); err == nil && should {
		if newToks, newGen, rErr := refreshAndSave(); rErr == nil {
			tokens = newToks
			gen = newGen
		} else {
			return nil, rErr
		}
	}

	body, hdr, status, reqErr := c.doRequest(ctx, tokens.AccessToken, tokens.AccountID)
	if reqErr != nil {
		var qe *QuotaError
		if errors.As(reqErr, &qe) {
			return nil, qe
		}
		if errors.Is(reqErr, context.Canceled) || errors.Is(reqErr, context.DeadlineExceeded) {
			return nil, &QuotaError{Code: "request_canceled"}
		}
		return nil, &QuotaError{Code: "request_failed", Message: reqErr.Error()}
	}

	if status == http.StatusUnauthorized {
		newToks, newGen, rErr := refreshAndSave()
		if rErr != nil {
			return nil, rErr
		}
		tokens = newToks
		gen = newGen
		body, hdr, status, reqErr = c.doRequest(ctx, tokens.AccessToken, tokens.AccountID)
		if reqErr != nil {
			var qe *QuotaError
			if errors.As(reqErr, &qe) {
				return nil, qe
			}
			if errors.Is(reqErr, context.Canceled) || errors.Is(reqErr, context.DeadlineExceeded) {
				return nil, &QuotaError{Code: "request_canceled"}
			}
			return nil, &QuotaError{Code: "request_failed", Message: reqErr.Error()}
		}
	}

	switch status {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, &QuotaError{Code: "auth_required", Status: status, Message: fmt.Sprintf("quota HTTP %d", status)}
	case http.StatusForbidden:
		return nil, &QuotaError{Code: "access_denied", Status: status, Message: fmt.Sprintf("quota HTTP %d", status)}
	case http.StatusTooManyRequests:
		retryAt := parseRetryAfter(hdr.Get("Retry-After"), c.nowFunc().UTC())
		return nil, &QuotaError{Code: "rate_limited", Status: status, RetryAt: retryAt, Message: fmt.Sprintf("quota HTTP %d", status)}
	default:
		return nil, &QuotaError{Code: "http_error", Status: status, Message: fmt.Sprintf("quota HTTP %d", status)}
	}

	var usage CodexUsageResponse
	if err := json.Unmarshal(body, &usage); err != nil {
		return nil, &QuotaError{Code: "invalid_response", Status: status, Message: "invalid_response"}
	}

	respAccountID := strings.TrimSpace(usage.AccountID)
	storedAccountID := strings.TrimSpace(tokens.AccountID)
	if respAccountID != "" && storedAccountID != "" && !strings.EqualFold(respAccountID, storedAccountID) {
		return nil, &QuotaError{
			Code:    "account_changed",
			Message: fmt.Sprintf("account_changed: expected %s, got %s", storedAccountID, respAccountID),
		}
	}

	data := c.parseUsageResponse(&usage, norm, tokens.AccountID, gen, now)
	if dateHdr := strings.TrimSpace(hdr.Get("Date")); dateHdr != "" {
		if parsed, err := http.ParseTime(dateHdr); err == nil {
			data.ServerDate = parsed.UTC()
		}
	}
	if data.PlanType != "" && acc.PlanType != data.PlanType {
		updated := acc.Clone()
		updated.PlanType = data.PlanType
		_ = c.store.SaveAccount(norm, updated)
	}
	return data, nil
}

func (c *quotaClient) doRequest(ctx context.Context, accessToken, accountID string) ([]byte, http.Header, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return nil, nil, 0, &QuotaError{Code: "invalid_request", Message: fmt.Sprintf("invalid_request: %v", err)}
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if strings.TrimSpace(accountID) != "" {
		req.Header.Set("ChatGPT-Account-Id", strings.TrimSpace(accountID))
	}
	req.Header.Set("User-Agent", defaultCodexUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, resp.Header, resp.StatusCode, err
	}
	return body, resp.Header, resp.StatusCode, nil
}

const (
	maxValidResetAtUnix       int64 = 0x3afff4417f
	maxValidResetAfterSeconds int64 = 31622400
)

func (c *quotaClient) parseUsageResponse(usage *CodexUsageResponse, email, accountID, generation string, now time.Time) *CodexQuotaData {
	d := &CodexQuotaData{
		Source:       SourceWhamUsageCurrent,
		Email:        email,
		AccountID:    strings.TrimSpace(accountID),
		Generation:   generation,
		RequestedAt:  now,
		FetchedAt:    c.nowFunc().UTC(),
		PlanType:     strings.TrimSpace(usage.PlanType),
		Fraction5h:   -1.0,
		FractionWeek: -1.0,
	}
	if d.AccountID == "" && strings.TrimSpace(usage.AccountID) != "" {
		d.AccountID = strings.TrimSpace(usage.AccountID)
	}
	if usage.DataAsOf != "" {
		if t, err := time.Parse(time.RFC3339Nano, usage.DataAsOf); err == nil {
			d.SourceAsOf = t.UTC()
		}
	}
	if usage.RateLimit == nil {
		d.ErrorCode = "no_data"
		return d
	}

	var fiveHour []*UsageWindow
	var weekly []*UsageWindow
	for _, w := range []*UsageWindow{usage.RateLimit.PrimaryWindow, usage.RateLimit.SecondaryWindow} {
		if w == nil {
			continue
		}
		switch {
		case w.LimitWindowSeconds >= 17940 && w.LimitWindowSeconds <= 18060:
			fiveHour = append(fiveHour, w)
		case w.LimitWindowSeconds >= 604740 && w.LimitWindowSeconds <= 604860:
			weekly = append(weekly, w)
		}
	}

	if len(fiveHour) > 0 {
		d.Fraction5h, d.Reset5h = normalizeUsageWindow(fiveHour[0], d.FetchedAt)
	}
	if len(weekly) > 0 {
		d.FractionWeek, d.ResetWeek = normalizeUsageWindow(weekly[0], d.FetchedAt)
	}

	d.IsWeeklyOnly = len(fiveHour) == 0 && len(weekly) > 0
	d.HasData = d.Fraction5h >= 0 || d.FractionWeek >= 0
	if !d.HasData {
		d.ErrorCode = "no_data"
	}
	return d
}

func normalizeUsageWindow(w *UsageWindow, now time.Time) (float64, time.Time) {
	if w == nil || w.UsedPercent == nil {
		return -1.0, time.Time{}
	}
	usedPct := *w.UsedPercent
	if math.IsNaN(usedPct) || math.IsInf(usedPct, 0) {
		return -1.0, time.Time{}
	}
	rem := math.Max(0.0, math.Min(1.0, (100.0-usedPct)/100.0))
	var resetAt time.Time
	if w.ResetAt != nil && *w.ResetAt >= 1 && *w.ResetAt <= maxValidResetAtUnix {
		resetAt = time.Unix(*w.ResetAt, 0).UTC()
	} else if w.ResetAfterSeconds != nil && *w.ResetAfterSeconds > 0 && *w.ResetAfterSeconds <= maxValidResetAfterSeconds {
		resetAt = now.Add(time.Duration(*w.ResetAfterSeconds) * time.Second).UTC()
	}
	return rem, resetAt
}

func parseRetryAfter(hdr string, now time.Time) time.Time {
	s := strings.TrimSpace(hdr)
	if s == "" {
		return now.Add(60 * time.Second)
	}
	if secs, err := strconv.ParseInt(s, 10, 64); err == nil && secs > 0 {
		return now.Add(time.Duration(secs) * time.Second)
	}
	if t, err := http.ParseTime(s); err == nil {
		return t.UTC()
	}
	return now.Add(60 * time.Second)
}

// SetActiveAuthPath configures a local session source before polling begins.
func (c *quotaClient) SetActiveAuthPath(path string) { c.activeAuthPath = strings.TrimSpace(path) }
