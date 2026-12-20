package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultPlaceholderModel = "MODEL_PLACEHOLDER_M318"
)

var pbtxtSelectedModelRe = regexp.MustCompile(`last_selected_agent_model:\s*"?([a-zA-Z0-9_./:-]+)"?`)

// Client communicates with a local Antigravity LanguageServerService over HTTP/Connect.
type Client struct {
	info       *ServerInfo
	httpClient *http.Client
}

// NewClient constructs a Client bound to a discovered ServerInfo.
func NewClient(info *ServerInfo) *Client {
	return &Client{
		info: info,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

// AuthStatus represents the response from LanguageServerService/GetAuthStatus.
type AuthStatus struct {
	HasValidAuth      bool           `json:"has_valid_auth"`
	Unified           bool           `json:"unified"`
	SessionGeneration string         `json:"session_generation,omitempty"`
	GrantedScopes     []string       `json:"granted_scopes,omitempty"`
	ErrorCode         string         `json:"error_code,omitempty"`
	ErrorMessage      string         `json:"error_message,omitempty"`
	Raw               map[string]any `json:"raw,omitempty"`
}

// UserStatus represents the response from LanguageServerService/GetUserStatus.
type UserStatus struct {
	Email       string         `json:"email"`
	Name        string         `json:"name,omitempty"`
	DisplayName string         `json:"display_name,omitempty"`
	Status      string         `json:"status,omitempty"`
	PlanName    string         `json:"plan_name,omitempty"`
	TeamsTier   string         `json:"teams_tier,omitempty"`
	Raw         map[string]any `json:"raw,omitempty"`
}

// TrajectoryPayload is the request payload for LoadTrajectory / SmartFocusConversation.
type TrajectoryPayload struct {
	CascadeID string `json:"cascadeId"`
}

// CascadeMessageItem is a text item in a SendUserCascadeMessage request.
type CascadeMessageItem struct {
	Text string `json:"text"`
}

// PlannerConfig configures the planner model for a cascade message.
type PlannerConfig struct {
	PlanModel      string            `json:"planModel"`
	RequestedModel map[string]string `json:"requestedModel"`
}

// CascadeConfig wraps PlannerConfig for SendUserCascadeMessage.
type CascadeConfig struct {
	PlannerConfig PlannerConfig `json:"plannerConfig"`
}

// SendCascadeMessagePayload is the JSON request body for SendUserCascadeMessage.
type SendCascadeMessagePayload struct {
	CascadeID     string               `json:"cascadeId"`
	Items         []CascadeMessageItem `json:"items"`
	CascadeConfig any                  `json:"cascadeConfig,omitempty"`
}

func (c *Client) validate() error {
	if c == nil || c.info == nil || c.info.Port <= 0 {
		return errors.New("connector client has invalid server info")
	}
	return nil
}

func (c *Client) postJSONWithTimeout(ctx context.Context, endpoint string, payload any, timeout time.Duration) (int, []byte, error) {
	if err := c.validate(); err != nil {
		return 0, nil, err
	}
	var bodyBytes []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, fmt.Errorf("failed marshaling request for %s: %w", endpoint, err)
		}
		bodyBytes = b
	} else {
		bodyBytes = []byte("{}")
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	fullURL := fmt.Sprintf("%s%s", c.info.BaseURL(), endpoint)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, fullURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, nil, fmt.Errorf("failed creating request for %s: %w", endpoint, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.info.CSRFToken != "" {
		req.Header.Set("X-Csrf-Token", c.info.CSRFToken)
		req.Header.Set("x-codeium-csrf-token", c.info.CSRFToken)
	}

	httpClient := c.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, respBody, nil
}

// GetAuthStatus queries LanguageServerService/GetAuthStatus.
func (c *Client) GetAuthStatus(ctx context.Context) (*AuthStatus, error) {
	endpoint := languageServerServicePrefix + "/GetAuthStatus"
	statusCode, body, err := c.postJSONWithTimeout(ctx, endpoint, map[string]any{}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("endpoint %s returned HTTP %d", endpoint, statusCode)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("invalid json response from %s: %w", endpoint, err)
	}

	out := &AuthStatus{Raw: raw}
	parseMap := func(m map[string]any) {
		if v, ok := m["hasValidAuth"].(bool); ok {
			out.HasValidAuth = v
		}
		if v, ok := m["has_valid_auth"].(bool); ok {
			out.HasValidAuth = v
		}
		if v, ok := m["unified"].(bool); ok {
			out.Unified = v
		}
		if v, ok := m["sessionGeneration"].(string); ok && v != "" {
			out.SessionGeneration = v
		}
		if v, ok := m["session_generation"].(string); ok && v != "" {
			out.SessionGeneration = v
		}
		if v, ok := m["errorCode"].(string); ok && v != "" {
			out.ErrorCode = v
		}
		if v, ok := m["error_code"].(string); ok && v != "" {
			out.ErrorCode = v
		}
		if v, ok := m["errorMessage"].(string); ok && v != "" {
			out.ErrorMessage = v
		}
		if v, ok := m["error_message"].(string); ok && v != "" {
			out.ErrorMessage = v
		}
		for _, k := range []string{"grantedScopes", "granted_scopes"} {
			if arr, ok := m[k].([]any); ok {
				for _, item := range arr {
					if s, ok := item.(string); ok {
						out.GrantedScopes = append(out.GrantedScopes, s)
					}
				}
			}
		}
	}
	parseMap(raw)
	if sub, ok := raw["authResult"].(map[string]any); ok {
		parseMap(sub)
	}
	if sub, ok := raw["auth_result"].(map[string]any); ok {
		parseMap(sub)
	}
	return out, nil
}

// GetUserStatus queries LanguageServerService/GetUserStatus.
func (c *Client) GetUserStatus(ctx context.Context) (*UserStatus, error) {
	endpoint := languageServerServicePrefix + "/GetUserStatus"
	statusCode, body, err := c.postJSONWithTimeout(ctx, endpoint, map[string]any{}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("endpoint %s returned HTTP %d", endpoint, statusCode)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("invalid json response from %s: %w", endpoint, err)
	}

	out := &UserStatus{Raw: raw}
	parseUser := func(m map[string]any) {
		if v, ok := m["email"].(string); ok && strings.TrimSpace(v) != "" {
			out.Email = strings.TrimSpace(v)
		}
		if v, ok := m["name"].(string); ok && strings.TrimSpace(v) != "" {
			out.Name = strings.TrimSpace(v)
		}
		if v, ok := m["displayName"].(string); ok && strings.TrimSpace(v) != "" {
			out.DisplayName = strings.TrimSpace(v)
		}
		if v, ok := m["display_name"].(string); ok && strings.TrimSpace(v) != "" {
			out.DisplayName = strings.TrimSpace(v)
		}
		if v, ok := m["status"].(string); ok && strings.TrimSpace(v) != "" {
			out.Status = strings.TrimSpace(v)
		}
		if v, ok := m["planName"].(string); ok && strings.TrimSpace(v) != "" {
			out.PlanName = strings.TrimSpace(v)
		}
		if v, ok := m["teamsTier"].(string); ok && strings.TrimSpace(v) != "" {
			out.TeamsTier = strings.TrimSpace(v)
		}
		if ps, ok := m["planStatus"].(map[string]any); ok {
			if pi, ok := ps["planInfo"].(map[string]any); ok {
				if v, ok := pi["planName"].(string); ok && strings.TrimSpace(v) != "" {
					out.PlanName = strings.TrimSpace(v)
				}
				if v, ok := pi["teamsTier"].(string); ok && strings.TrimSpace(v) != "" {
					out.TeamsTier = strings.TrimSpace(v)
				}
			}
		}
	}
	parseUser(raw)
	if sub, ok := raw["userStatus"].(map[string]any); ok {
		parseUser(sub)
	}
	if sub, ok := raw["user_status"].(map[string]any); ok {
		parseUser(sub)
	}
	return out, nil
}

// AuthLogout invokes LanguageServerService/AuthLogout to clear the live LS auth state.
func (c *Client) AuthLogout(ctx context.Context) error {
	endpoint := languageServerServicePrefix + "/AuthLogout"
	statusCode, _, err := c.postJSONWithTimeout(ctx, endpoint, map[string]any{}, 5*time.Second)
	if err != nil {
		return err
	}
	if statusCode < 200 || statusCode >= 300 {
		return fmt.Errorf("endpoint %s returned HTTP %d", endpoint, statusCode)
	}
	return nil
}

// LoadTrajectory loads a cascade trajectory by ID.
func (c *Client) LoadTrajectory(ctx context.Context, cascadeID string) error {
	endpoint := languageServerServicePrefix + "/LoadTrajectory"
	statusCode, _, err := c.postJSONWithTimeout(ctx, endpoint, TrajectoryPayload{CascadeID: cascadeID}, 10*time.Second)
	if err != nil {
		return fmt.Errorf("LoadTrajectory error: %w", err)
	}
	if statusCode < 200 || statusCode >= 300 {
		return fmt.Errorf("LoadTrajectory returned HTTP %d", statusCode)
	}
	return nil
}

// SmartFocusConversation focuses a conversation in the Antigravity UI.
func (c *Client) SmartFocusConversation(ctx context.Context, cascadeID string) error {
	endpoint := languageServerServicePrefix + "/SmartFocusConversation"
	statusCode, _, err := c.postJSONWithTimeout(ctx, endpoint, TrajectoryPayload{CascadeID: cascadeID}, 5*time.Second)
	if err != nil {
		return err
	}
	if statusCode < 200 || statusCode >= 300 {
		return fmt.Errorf("SmartFocusConversation returned HTTP %d", statusCode)
	}
	return nil
}

func readPbtxtSelectedModel() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	p := filepath.Join(home, ".gemini", "antigravity", "antigravity_state.pbtxt")
	raw, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	m := pbtxtSelectedModelRe.FindSubmatch(raw)
	if len(m) >= 2 {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

// DiscoverActiveAgentModel discovers the currently selected agent model ID from LS or local state.
func (c *Client) DiscoverActiveAgentModel(ctx context.Context) (string, error) {
	if cfg, err := c.GetCascadeModelConfig(ctx); err == nil && cfg != nil {
		if sel := SelectActiveCascadeModelConfig(cfg); sel != nil {
			if id := strings.TrimSpace(sel.ModelOrAlias.Model); id != "" {
				return id, nil
			}
			if id := strings.TrimSpace(sel.ModelID); id != "" {
				return id, nil
			}
		}
	}
	if pb := readPbtxtSelectedModel(); pb != "" {
		return pb, nil
	}
	return defaultPlaceholderModel, nil
}

// DiscoverVerifiedActiveAgentModel resolves the active model ID, verifying it against the LS model catalog when possible.
func (c *Client) DiscoverVerifiedActiveAgentModel(ctx context.Context) (string, bool, error) {
	if cfg, err := c.GetCascadeModelConfig(ctx); err == nil && cfg != nil {
		if sel := SelectActiveCascadeModelConfig(cfg); sel != nil {
			id := strings.TrimSpace(sel.ModelOrAlias.Model)
			if id == "" {
				id = strings.TrimSpace(sel.ModelID)
			}
			if id != "" {
				return id, true, nil
			}
		}
	}
	if pb := readPbtxtSelectedModel(); pb != "" {
		return pb, false, nil
	}
	return defaultPlaceholderModel, false, nil
}

// SendUserCascadeMessage sends a user message to a cascade conversation.
func (c *Client) SendUserCascadeMessage(ctx context.Context, payload SendCascadeMessagePayload) error {
	endpoint := languageServerServicePrefix + "/SendUserCascadeMessage"
	statusCode, _, err := c.postJSONWithTimeout(ctx, endpoint, payload, 15*time.Second)
	if err != nil {
		return fmt.Errorf("SendUserCascadeMessage error: %w", err)
	}
	if statusCode < 200 || statusCode >= 300 {
		return fmt.Errorf("SendUserCascadeMessage returned HTTP %d", statusCode)
	}
	return nil
}
