package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
)

const maxOnboardPollAttempts = 15

type rawIneligibleTier struct {
	ReasonCode    string `json:"reasonCode"`
	ReasonMessage string `json:"reasonMessage"`
	TierID        string `json:"tierId"`
	TierName      string `json:"tierName"`
}

type rawCodeAssistResponse struct {
	CurrentTier struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		UsesGcpTos *bool  `json:"usesGcpTos"`
	} `json:"currentTier"`
	PaidTier struct {
		ID               string `json:"id"`
		Name             string `json:"name"`
		UsesGcpTos       *bool  `json:"usesGcpTos"`
		AvailableCredits []struct {
			CreditType                  string `json:"creditType"`
			CreditAmount                string `json:"creditAmount"`
			MinimumCreditAmountForUsage string `json:"minimumCreditAmountForUsage"`
			MinimumCreditAmountForUse   string `json:"minimumCreditAmountForUse"`
		} `json:"availableCredits"`
	} `json:"paidTier"`
	AllowedTiers []struct {
		ID         string `json:"id"`
		IsDefault  bool   `json:"isDefault"`
		UsesGcpTos *bool  `json:"usesGcpTos"`
	} `json:"allowedTiers"`
	IneligibleTiers         []rawIneligibleTier `json:"ineligibleTiers"`
	CloudaicompanionProject json.RawMessage     `json:"cloudaicompanionProject"`
}

type onboardOperationResponse struct {
	Name     string `json:"name"`
	Done     bool   `json:"done"`
	Response struct {
		CloudaicompanionProject json.RawMessage `json:"cloudaicompanionProject"`
	} `json:"response"`
}

// ProjectMetadataResult holds tier, project ID, TOS flags, and credits from loadCodeAssist.
type ProjectMetadataResult struct {
	Tier          string
	ProjectID     string
	IsGcpTos      bool
	Credits       []CreditInfo
	TosBlocked    bool
	TosReason     string
	ValidationURL string
	QuotaError    *QuotaFetchError
}

func extractProjectID(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return model.SanitizeCloudCodeProjectID(s)
	}
	var obj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return model.SanitizeCloudCodeProjectID(obj.ID)
	}
	return ""
}

func resolveOnboardTierID(resp *rawCodeAssistResponse) string {
	if resp == nil {
		return "LEGACY"
	}
	for _, t := range resp.AllowedTiers {
		if t.IsDefault && strings.TrimSpace(t.ID) != "" {
			return strings.TrimSpace(t.ID)
		}
	}
	if len(resp.AllowedTiers) > 0 && strings.TrimSpace(resp.AllowedTiers[0].ID) != "" {
		return strings.TrimSpace(resp.AllowedTiers[0].ID)
	}
	return "LEGACY"
}

func parseCodeAssistResponse(body []byte) (*ProjectMetadataResult, *rawCodeAssistResponse, error) {
	var parsed rawCodeAssistResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil, err
	}
	res := &ProjectMetadataResult{
		ProjectID: extractProjectID(parsed.CloudaicompanionProject),
	}

	rawTier := strings.TrimSpace(parsed.PaidTier.ID)
	if rawTier == "" {
		rawTier = strings.TrimSpace(parsed.PaidTier.Name)
	}
	if rawTier == "" {
		rawTier = strings.TrimSpace(parsed.CurrentTier.ID)
	}
	if rawTier == "" {
		rawTier = strings.TrimSpace(parsed.CurrentTier.Name)
	}
	res.Tier = NormalizeTier(rawTier)

	if parsed.PaidTier.UsesGcpTos != nil {
		res.IsGcpTos = *parsed.PaidTier.UsesGcpTos
	} else if parsed.CurrentTier.UsesGcpTos != nil {
		res.IsGcpTos = *parsed.CurrentTier.UsesGcpTos
	}

	for _, cr := range parsed.PaidTier.AvailableCredits {
		minUse := strings.TrimSpace(cr.MinimumCreditAmountForUse)
		if minUse == "" {
			minUse = strings.TrimSpace(cr.MinimumCreditAmountForUsage)
		}
		res.Credits = append(res.Credits, CreditInfo{
			CreditType:                strings.TrimSpace(cr.CreditType),
			CreditAmount:              strings.TrimSpace(cr.CreditAmount),
			MinimumCreditAmountForUse: minUse,
		})
	}

	if res.Tier == "" && len(parsed.IneligibleTiers) > 0 {
		for _, inelig := range parsed.IneligibleTiers {
			code := strings.ToUpper(strings.TrimSpace(inelig.ReasonCode))
			if code == "GOOGLE_TOS_NOT_SUPPORTED_BY_CLIENT" {
				res.TosBlocked = false
				res.TosReason = strings.TrimSpace(inelig.ReasonMessage)
				if res.TosReason == "" {
					res.TosReason = code
				}
				break
			}
			if connector.IsTOSViolationError(inelig.ReasonCode, inelig.ReasonMessage, "", "") {
				res.TosBlocked = true
				res.TosReason = strings.TrimSpace(inelig.ReasonMessage)
				if res.TosReason == "" {
					res.TosReason = inelig.ReasonCode
				}
				break
			}
		}
	}
	return res, &parsed, nil
}

func (c *QuotaClient) onboardOperationURL(opName string, ccCtx *CloudCodeContext) string {
	base := c.customBaseURL()
	if base == "" {
		base = ResolveCloudCodeBaseURL(ccCtx)
	}
	trimmed := strings.TrimLeft(strings.TrimSpace(opName), "/")
	if strings.HasPrefix(trimmed, "v1internal/") {
		return base + "/" + trimmed
	}
	return base + "/v1internal/" + trimmed
}

func (c *QuotaClient) tryOnboardUser(ctx context.Context, accessToken, tierID string, ccCtx *CloudCodeContext) (string, error) {
	endpoint := c.OnboardUserEndpoint(ccCtx)
	projectID := ""
	if ccCtx != nil {
		projectID = model.SanitizeCloudCodeProjectID(ccCtx.ProjectID)
	}
	payload := map[string]any{
		"tierId":   tierID,
		"metadata": buildCloudCodeMetadata(projectID),
	}
	if projectID != "" {
		payload["cloudaicompanionProject"] = projectID
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	c.applyCloudCodeHeaders(req, accessToken, c.LoadCodeAssistUserAgent(), ccCtx)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("onboardUser returned HTTP %d", resp.StatusCode)
	}
	var op onboardOperationResponse
	if err := json.Unmarshal(respBody, &op); err != nil {
		return "", err
	}
	if pid := extractProjectID(op.Response.CloudaicompanionProject); pid != "" || op.Done || strings.TrimSpace(op.Name) == "" {
		return pid, nil
	}

	pollInterval := c.onboardPollInterval
	if pollInterval <= 0 {
		pollInterval = 500 * time.Millisecond
	}
	pollURL := c.onboardOperationURL(op.Name, ccCtx)

	for attempt := 0; attempt < maxOnboardPollAttempts; attempt++ {
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}

		pollReq, perr := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if perr != nil {
			return "", perr
		}
		c.applyCloudCodeHeaders(pollReq, accessToken, c.LoadCodeAssistUserAgent(), ccCtx)

		pollResp, derr := c.httpClient.Do(pollReq)
		if derr != nil {
			return "", derr
		}
		pollBody, rerr := io.ReadAll(io.LimitReader(pollResp.Body, 1024*1024))
		_ = pollResp.Body.Close()
		if rerr != nil {
			return "", rerr
		}
		if pollResp.StatusCode < 200 || pollResp.StatusCode >= 300 {
			return "", fmt.Errorf("onboardUser poll returned HTTP %d", pollResp.StatusCode)
		}

		var pollOp onboardOperationResponse
		if uerr := json.Unmarshal(pollBody, &pollOp); uerr != nil {
			return "", uerr
		}
		if pollOp.Done {
			return extractProjectID(pollOp.Response.CloudaicompanionProject), nil
		}
		if pid := extractProjectID(pollOp.Response.CloudaicompanionProject); pid != "" {
			return pid, nil
		}
	}
	return "", fmt.Errorf("onboardUser operation %s did not complete after %d polls", op.Name, maxOnboardPollAttempts)
}

// FetchProjectMetadataWithContext calls loadCodeAssist to retrieve tier, project ID, credits, and TOS status.
func (c *QuotaClient) FetchProjectMetadataWithContext(ctx context.Context, accessToken, email string, ccCtx *CloudCodeContext) (*ProjectMetadataResult, error) {
	endpoint := c.CodeAssistEndpoint(ccCtx)
	projectID := ""
	if ccCtx != nil {
		projectID = model.SanitizeCloudCodeProjectID(ccCtx.ProjectID)
	}
	bodyBytes, err := json.Marshal(buildLoadCodeAssistPayload(projectID))
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	c.applyCloudCodeHeaders(req, accessToken, c.LoadCodeAssistUserAgent(), ccCtx)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// If daily endpoint returned 403/404, retry once on prod Cloud Code endpoint for paidTier/PRO detection.
		if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound) &&
			strings.HasPrefix(endpoint, DefaultDailyCloudCodeBaseURL) {
			prodEndpoint := DefaultProdCloudCodeBaseURL + pathLoadCodeAssist
			if req2, rerr2 := http.NewRequestWithContext(ctx, http.MethodPost, prodEndpoint, bytes.NewReader(bodyBytes)); rerr2 == nil {
				c.applyCloudCodeHeaders(req2, accessToken, c.LoadCodeAssistUserAgent(), ccCtx)
				if resp2, derr2 := c.httpClient.Do(req2); derr2 == nil {
					body2, _ := io.ReadAll(io.LimitReader(resp2.Body, 2*1024*1024))
					_ = resp2.Body.Close()
					if resp2.StatusCode >= 200 && resp2.StatusCode < 300 {
						if meta2, _, perr2 := parseCodeAssistResponse(body2); perr2 == nil && meta2 != nil {
							return meta2, nil
						}
					}
				}
			}
		}
		qErr := ParseGoogleAPIErrorWithEmail(resp.StatusCode, respBody, email)
		return &ProjectMetadataResult{
			QuotaError:    qErr,
			ValidationURL: qErr.ValidationURL,
			TosBlocked:    qErr.ErrorKind == "VALIDATION_REQUIRED" || qErr.ErrorKind == "TOS_VIOLATION",
			TosReason:     qErr.Message,
		}, qErr
	}

	meta, rawResp, err := parseCodeAssistResponse(respBody)
	if err != nil {
		return nil, err
	}
	if meta.ProjectID == "" && !meta.TosBlocked {
		onboardTier := resolveOnboardTierID(rawResp)
		if onboardPID, oerr := c.tryOnboardUser(ctx, accessToken, onboardTier, ccCtx); oerr == nil && onboardPID != "" {
			meta.ProjectID = onboardPID
		}
	}
	return meta, nil
}

// FetchTier queries loadCodeAssist and returns the normalized tier label for accessToken.
func (c *QuotaClient) FetchTier(ctx context.Context, accessToken, email string) (string, error) {
	meta, err := c.FetchProjectMetadataWithContext(ctx, accessToken, email, nil)
	if err != nil {
		return "", err
	}
	if meta == nil {
		return "", nil
	}
	return meta.Tier, nil
}
