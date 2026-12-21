package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
)

// QuotaClientInterface defines the methods used by TelemetryPool to fetch quota data.
type QuotaClientInterface interface {
	RetrieveUserQuota(ctx context.Context, email, refreshToken string) (*AccountQuotaData, error)
	RetrieveUserQuotaWithToken(ctx context.Context, email string, token *model.TokenData) (*AccountQuotaData, *model.TokenData, error)
}

// QuotaClient fetches Antigravity quota, tier, and model availability from Google Cloud Code APIs.
type QuotaClient struct {
	refresher               connector.OAuthRefresher
	endpoint                string
	codeAssistEndpoint      string
	onboardUserEndpoint     string
	availableModelsEndpoint string
	httpClient              *http.Client
	userAgent               string
	retryDelay              time.Duration
	onboardPollInterval     time.Duration
}

// NewQuotaClient creates a QuotaClient backed by refresher.
func NewQuotaClient(refresher connector.OAuthRefresher) *QuotaClient {
	if refresher == nil {
		refresher = connector.NewGoogleOAuthRefresher("", "", "", nil)
	}
	return &QuotaClient{
		refresher:           refresher,
		httpClient:          &http.Client{Timeout: 20 * time.Second},
		userAgent:           BuildCloudCodeHubUserAgent(),
		retryDelay:          500 * time.Millisecond,
		onboardPollInterval: 500 * time.Millisecond,
	}
}

// UserAgent returns the User-Agent header used for Cloud Code quota requests.
func (c *QuotaClient) UserAgent() string {
	if c == nil || strings.TrimSpace(c.userAgent) == "" {
		return BuildCloudCodeHubUserAgent()
	}
	return c.userAgent
}

// SetUserAgent overrides the User-Agent header used by QuotaClient.
func (c *QuotaClient) SetUserAgent(ua string) {
	if c != nil && strings.TrimSpace(ua) != "" {
		c.userAgent = strings.TrimSpace(ua)
	}
}

// LoadCodeAssistUserAgent returns the User-Agent header used for loadCodeAssist / onboardUser calls.
func (c *QuotaClient) LoadCodeAssistUserAgent() string {
	return c.UserAgent()
}

func isSpuriousLicenseError(err *QuotaFetchError) bool {
	if err == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(err.ErrorKind), "SUBSCRIPTION_REQUIRED") {
		return true
	}
	msg := strings.ToLower(err.Message)
	return strings.Contains(msg, "valid license") || strings.Contains(msg, "#3501")
}

func isExplicitQuotaDenial(err *QuotaFetchError) bool {
	if err == nil {
		return false
	}
	reason := strings.ToUpper(strings.TrimSpace(err.ErrorKind))
	if reason == "VALIDATION_REQUIRED" || reason == "TOS_VIOLATION" {
		return true
	}
	if strings.TrimSpace(err.ValidationURL) != "" {
		return true
	}
	return strings.Contains(strings.ToLower(err.Message), "verify your account")
}

func isEnterpriseGcpTosContext(authMethod string, isGcpTos bool, projectID string) bool {
	if strings.EqualFold(strings.TrimSpace(authMethod), "gcp") {
		return true
	}
	return isGcpTos && !isConsumerDefaultProjectID(projectID)
}

func isEnterpriseGcpTosFromContext(ccCtx *CloudCodeContext) bool {
	if ccCtx == nil {
		return false
	}
	return isEnterpriseGcpTosContext(ccCtx.AuthMethod, ccCtx.IsGcpTos, ccCtx.ProjectID)
}

func isEnterpriseGcpTosFromToken(token *model.TokenData) bool {
	if token == nil {
		return false
	}
	isGcp := token.IsGcpTos != nil && *token.IsGcpTos
	return isEnterpriseGcpTosContext(token.AuthMethod, isGcp, token.ProjectID)
}

func (c *QuotaClient) applyCloudCodeHeaders(req *http.Request, accessToken, ua string, ccCtx *CloudCodeContext) {
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", ua)
	req.Header.Set("X-Goog-Api-Client", "gl-node/22.21.1")
	if !isEnterpriseGcpTosFromContext(ccCtx) {
		req.Header.Set("X-Aicode-Account-Track", "consumer")
	}
}

// RetrieveUserQuota refreshes the token for refreshToken and fetches quota for email.
func (c *QuotaClient) RetrieveUserQuota(ctx context.Context, email, refreshToken string) (*AccountQuotaData, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, fmt.Errorf("no refresh token available for account %s", email)
	}
	tok := &model.TokenData{
		Email:        email,
		RefreshToken: refreshToken,
	}
	data, _, err := c.RetrieveUserQuotaWithToken(ctx, email, tok)
	return data, err
}

// RetrieveUserQuotaWithToken ensures token is fresh and fetches full quota, tier, and models for email.
func (c *QuotaClient) RetrieveUserQuotaWithToken(ctx context.Context, email string, token *model.TokenData) (*AccountQuotaData, *model.TokenData, error) {
	if c == nil {
		return nil, token, errors.New("quota client is nil")
	}
	if token == nil || !token.IsValid() {
		return nil, token, fmt.Errorf("invalid token data for account %s", email)
	}

	tokCopy := *token
	if _, err := connector.EnsureFreshToken(ctx, c.refresher, &tokCopy); err != nil {
		status := QuotaStatusError
		if errors.Is(err, connector.ErrRefreshTokenRevoked) || errors.Is(err, connector.ErrNoRefreshToken) {
			status = QuotaStatusUnauthorized
		}
		out := &AccountQuotaData{
			Email:        strings.ToLower(strings.TrimSpace(email)),
			Status:       status,
			ErrorMessage: err.Error(),
			LastUpdated:  time.Now().UTC(),
		}
		return out, &tokCopy, err
	}

	ccCtx := &CloudCodeContext{
		ProjectID:  model.SanitizeCloudCodeProjectID(tokCopy.ProjectID),
		IsGcpTos:   isEnterpriseGcpTosFromToken(&tokCopy),
		AuthMethod: tokCopy.AuthMethod,
		Unified:    tokCopy.Unified,
	}

	out := &AccountQuotaData{
		Email:       strings.ToLower(strings.TrimSpace(email)),
		ProjectID:   ccCtx.ProjectID,
		IsGcpTos:    ccCtx.IsGcpTos,
		LastUpdated: time.Now().UTC(),
	}

	// 1. Fetch project metadata / tier via loadCodeAssist (+ onboardUser if needed)
	metaCtx, cancelMeta := context.WithTimeout(ctx, 15*time.Second)
	meta, _ := c.FetchProjectMetadataWithContext(metaCtx, tokCopy.AccessToken, email, ccCtx)
	cancelMeta()
	if meta != nil {
		if meta.Tier != "" {
			out.Tier = meta.Tier
		}
		if meta.ProjectID != "" {
			out.ProjectID = meta.ProjectID
			ccCtx.ProjectID = meta.ProjectID
		}
		out.IsGcpTos = meta.IsGcpTos
		ccCtx.IsGcpTos = meta.IsGcpTos
		out.Credits = meta.Credits
		if meta.ValidationURL != "" {
			out.ValidationURL = meta.ValidationURL
		}
		if meta.TosBlocked {
			out.TosBlocked = true
			out.TosBlockSource = "load_code_assist"
			out.TosReason = meta.TosReason
		} else if meta.TosReason != "" {
			out.TosReason = meta.TosReason
		}
		if meta.QuotaError != nil {
			out.QuotaError = meta.QuotaError
			if meta.QuotaError.Code == http.StatusForbidden {
				out.IsForbidden = true
			}
		}
		isGcp := meta.IsGcpTos
		tokCopy.UpdateCloudCodeContext(meta.ProjectID, &isGcp)
	}

	// 2. Fetch fetchAvailableModels
	if models, ferr := c.fetchAvailableModels(ctx, tokCopy.AccessToken, ccCtx); ferr == nil && len(models) > 0 {
		out.Models = appendQuotaSummaryModels(out.Models, models)
	}

	// 3. Single POST to retrieveUserQuotaSummary (parses both modern summary and legacy buckets/quotaBuckets JSON)
	summaryURL := c.QuotaSummaryEndpoint(ccCtx)
	summaryPayload := map[string]any{}
	if ccCtx.ProjectID != "" {
		summaryPayload["project"] = ccCtx.ProjectID
	}
	if reqBytes, merr := json.Marshal(summaryPayload); merr == nil {
		req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, summaryURL, bytes.NewReader(reqBytes))
		if rerr == nil {
			c.applyCloudCodeHeaders(req, tokCopy.AccessToken, c.UserAgent(), ccCtx)
			resp, derr := c.httpClient.Do(req)
			if derr == nil {
				defer resp.Body.Close()
				body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
				if readErr != nil {
					out.QuotaSummaryStale = true
					out.QuotaSummaryError = readErr.Error()
				} else if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					if buckets, items, perr := ParseQuotaSummaryWithBuckets(body); perr == nil && len(buckets) > 0 {
						out.RawBuckets = append(out.RawBuckets, buckets...)
						out.Models = appendQuotaSummaryModels(out.Models, items)
					} else {
						out.QuotaSummaryStale = true
						out.QuotaSummaryError = "empty quota summary"
						if perr != nil {
							out.QuotaSummaryError = perr.Error()
						}
					}
				} else {
					qErr := ParseGoogleAPIErrorWithEmail(resp.StatusCode, body, email)
					out.QuotaSummaryStale = true
					if !isSpuriousLicenseError(qErr) {
						out.QuotaSummaryError = qErr.Error()
					}
					if qErr.ValidationURL != "" && out.ValidationURL == "" {
						out.ValidationURL = qErr.ValidationURL
					}
					if isExplicitQuotaDenial(qErr) {
						if out.QuotaError == nil {
							out.QuotaError = qErr
						}
						if strings.EqualFold(qErr.ErrorKind, "TOS_VIOLATION") {
							out.IsForbidden = true
						}
					} else if !isSpuriousLicenseError(qErr) {
						if out.QuotaError == nil {
							out.QuotaError = qErr
						}
						if resp.StatusCode == http.StatusForbidden {
							out.IsForbidden = true
						}
					}
				}
			} else {
				out.QuotaSummaryStale = true
				out.QuotaSummaryError = derr.Error()
			}
		} else {
			out.QuotaSummaryStale = true
			out.QuotaSummaryError = rerr.Error()
		}
	}

	// Clear spurious SUBSCRIPTION_REQUIRED / valid license (#3501) error if quota data was obtained.
	if len(out.Models) > 0 || len(out.RawBuckets) > 0 {
		if isSpuriousLicenseError(out.QuotaError) {
			out.QuotaError = nil
			out.IsForbidden = false
		}
		if strings.Contains(strings.ToLower(out.QuotaSummaryError), "valid license") || strings.Contains(out.QuotaSummaryError, "#3501") {
			out.QuotaSummaryError = ""
		}
		if strings.Contains(strings.ToLower(out.ErrorMessage), "valid license") || strings.Contains(out.ErrorMessage, "#3501") {
			out.ErrorMessage = ""
		}
	}

	ResolveCanonicalBuckets(out)
	return out, &tokCopy, nil
}
