package telemetry

import (
	"net/url"
	"runtime"
	"strings"

	"switchacc/internal/engines/antigravity/model"
)

const (
	DefaultDailyCloudCodeBaseURL = "https://daily-cloudcode-pa.googleapis.com"
	DefaultProdCloudCodeBaseURL  = "https://cloudcode-pa.googleapis.com"

	defaultCloudCodePluginVersion = "1.0.3.5"

	pathRetrieveUserQuota        = "/v1internal:retrieveUserQuota"
	pathRetrieveUserQuotaSummary = "/v1internal:retrieveUserQuotaSummary"
	pathLoadCodeAssist           = "/v1internal:loadCodeAssist"
	pathOnboardUser              = "/v1internal:onboardUser"
	pathFetchAvailableModels     = "/v1internal:fetchAvailableModels"
)

func isConsumerDefaultProjectID(projectID string) bool {
	pid := model.SanitizeCloudCodeProjectID(projectID)
	if pid == "" {
		return true
	}
	return strings.EqualFold(pid, "aicode-consumers") || strings.EqualFold(pid, "projects/aicode-consumers")
}

// ResolveCloudCodeBaseURL selects the Cloud Code base URL for the given account context.
func ResolveCloudCodeBaseURL(ctx *CloudCodeContext) string {
	if ctx != nil && ctx.IsGcpTos && !isConsumerDefaultProjectID(ctx.ProjectID) {
		return DefaultProdCloudCodeBaseURL
	}
	return DefaultDailyCloudCodeBaseURL
}

func (c *QuotaClient) customBaseURL() string {
	if c == nil || strings.TrimSpace(c.endpoint) == "" {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(c.endpoint))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// CodeAssistEndpoint returns the resolved loadCodeAssist endpoint URL.
func (c *QuotaClient) CodeAssistEndpoint(ctx *CloudCodeContext) string {
	if c != nil && strings.TrimSpace(c.codeAssistEndpoint) != "" {
		return strings.TrimSpace(c.codeAssistEndpoint)
	}
	if base := c.customBaseURL(); base != "" {
		return base + pathLoadCodeAssist
	}
	return ResolveCloudCodeBaseURL(ctx) + pathLoadCodeAssist
}

// SetCodeAssistEndpoint overrides the loadCodeAssist endpoint URL.
func (c *QuotaClient) SetCodeAssistEndpoint(endpoint string) {
	if c != nil {
		c.codeAssistEndpoint = strings.TrimSpace(endpoint)
	}
}

// OnboardUserEndpoint returns the resolved onboardUser endpoint URL.
func (c *QuotaClient) OnboardUserEndpoint(ctx *CloudCodeContext) string {
	if c != nil && strings.TrimSpace(c.onboardUserEndpoint) != "" {
		return strings.TrimSpace(c.onboardUserEndpoint)
	}
	if base := c.customBaseURL(); base != "" {
		return base + pathOnboardUser
	}
	return ResolveCloudCodeBaseURL(ctx) + pathOnboardUser
}

// SetOnboardUserEndpoint overrides the onboardUser endpoint URL.
func (c *QuotaClient) SetOnboardUserEndpoint(endpoint string) {
	if c != nil {
		c.onboardUserEndpoint = strings.TrimSpace(endpoint)
	}
}

// AvailableModelsEndpoint returns the resolved fetchAvailableModels endpoint URL.
func (c *QuotaClient) AvailableModelsEndpoint(ctx *CloudCodeContext) string {
	if c != nil && strings.TrimSpace(c.availableModelsEndpoint) != "" {
		return strings.TrimSpace(c.availableModelsEndpoint)
	}
	if base := c.customBaseURL(); base != "" {
		return base + pathFetchAvailableModels
	}
	return ResolveCloudCodeBaseURL(ctx) + pathFetchAvailableModels
}

// SetAvailableModelsEndpoint overrides the fetchAvailableModels endpoint URL.
func (c *QuotaClient) SetAvailableModelsEndpoint(endpoint string) {
	if c != nil {
		c.availableModelsEndpoint = strings.TrimSpace(endpoint)
	}
}

// QuotaSummaryEndpoint returns the resolved retrieveUserQuotaSummary endpoint URL.
func (c *QuotaClient) QuotaSummaryEndpoint(ctx *CloudCodeContext) string {
	if base := c.customBaseURL(); base != "" {
		return base + pathRetrieveUserQuotaSummary
	}
	return ResolveCloudCodeBaseURL(ctx) + pathRetrieveUserQuotaSummary
}

func cloudCodePlatform() string {
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "arm64" {
			return "WINDOWS_ARM64"
		}
		return "WINDOWS_AMD64"
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "DARWIN_ARM64"
		}
		return "DARWIN_AMD64"
	case "linux":
		if runtime.GOARCH == "arm64" {
			return "LINUX_ARM64"
		}
		return "LINUX_AMD64"
	default:
		return "WINDOWS_AMD64"
	}
}

func buildCloudCodeMetadata(projectID string) map[string]any {
	meta := map[string]any{
		"ideName":       "antigravity",
		"ideType":       "ANTIGRAVITY",
		"ideVersion":    resolveCloudCodeVersion(),
		"pluginVersion": defaultCloudCodePluginVersion,
		"platform":      cloudCodePlatform(),
		"updateChannel": "stable",
		"pluginType":    "GEMINI",
	}
	if pid := model.SanitizeCloudCodeProjectID(projectID); pid != "" {
		meta["duetProject"] = pid
	}
	return meta
}

func buildLoadCodeAssistPayload(projectID string) map[string]any {
	pid := model.SanitizeCloudCodeProjectID(projectID)
	payload := map[string]any{
		"metadata": buildCloudCodeMetadata(pid),
		"mode":     "FULL_ELIGIBILITY_CHECK",
	}
	if pid != "" {
		payload["cloudaicompanionProject"] = pid
	}
	return payload
}
