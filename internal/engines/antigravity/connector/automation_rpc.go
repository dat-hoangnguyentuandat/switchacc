package connector

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxConnectFrameBytes = 64 * 1024 * 1024

// ModelOrAlias identifies a model by enum ID and optional alias.
type ModelOrAlias struct {
	Model string `json:"model"`
	Alias string `json:"alias,omitempty"`
}

// ClientModelConfig describes a model entry returned by GetCascadeModelConfigData.
type ClientModelConfig struct {
	ModelOrAlias ModelOrAlias `json:"modelOrAlias"`
	ModelID      string       `json:"modelId,omitempty"`
	Label        string       `json:"label,omitempty"`
	Description  string       `json:"description,omitempty"`
	Disabled     bool         `json:"disabled,omitempty"`
	IsSelected   bool         `json:"isSelected,omitempty"`
	Selected     bool         `json:"selected,omitempty"`
}

// EffectiveAlias returns the best alias/label string for this model config.
func (c ClientModelConfig) EffectiveAlias() string {
	if strings.TrimSpace(c.ModelOrAlias.Alias) != "" {
		return strings.TrimSpace(c.ModelOrAlias.Alias)
	}
	if strings.TrimSpace(c.Label) != "" {
		return strings.TrimSpace(c.Label)
	}
	if strings.TrimSpace(c.ModelOrAlias.Model) != "" {
		return strings.TrimSpace(c.ModelOrAlias.Model)
	}
	return strings.TrimSpace(c.ModelID)
}

// CascadeModelConfigData is the response schema from GetCascadeModelConfigData.
type CascadeModelConfigData struct {
	DefaultOverrideModelConfig *ClientModelConfig  `json:"defaultOverrideModelConfig,omitempty"`
	ClientModelConfigs         []ClientModelConfig `json:"clientModelConfigs,omitempty"`
}

// StepError represents an error reported on the last step of an agent trajectory.
type StepError struct {
	Code           string `json:"code,omitempty"`
	Message        string `json:"message,omitempty"`
	Type           string `json:"type,omitempty"`
	Details        string `json:"details,omitempty"`
	HTTPStatusCode int    `json:"httpStatusCode,omitempty"`
}

// UnmarshalJSON flexibly decodes StepError from flat or nested LS error objects.
func (e *StepError) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		var s string
		if serr := json.Unmarshal(trimmed, &s); serr == nil {
			e.Message = strings.TrimSpace(s)
			return nil
		}
		return err
	}

	pickStr := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	pickInt := func(m map[string]any, keys ...string) int {
		for _, k := range keys {
			switch v := m[k].(type) {
			case float64:
				if v != 0 {
					return int(v)
				}
			case int:
				if v != 0 {
					return v
				}
			}
		}
		return 0
	}

	var out StepError
	apply := func(m map[string]any) {
		if out.Code == "" {
			out.Code = pickStr(m, "code", "errorCode", "error_code")
		}
		if out.Message == "" {
			out.Message = pickStr(m, "message", "shortError", "fullError", "errorMessage", "error_message")
		}
		if out.Type == "" {
			out.Type = pickStr(m, "type", "errorType", "error_type")
		}
		if out.Details == "" {
			out.Details = pickStr(m, "details", "fullError", "errorDetails")
		}
		if out.HTTPStatusCode == 0 {
			out.HTTPStatusCode = pickInt(m, "httpStatusCode", "http_status_code", "statusCode")
		}
	}

	apply(raw)
	for _, nestedKey := range []string{"error", "stepError", "lastStepError"} {
		if sub, ok := raw[nestedKey].(map[string]any); ok {
			apply(sub)
		}
	}
	*e = out
	return nil
}

// AgentStateUpdate represents a decoded frame from StreamAgentStateUpdates.
type AgentStateUpdate struct {
	ConversationID    string          `json:"conversationId,omitempty"`
	Status            string          `json:"status,omitempty"`
	TerminationReason string          `json:"terminationReason,omitempty"`
	LastStepError     *StepError      `json:"lastStepError,omitempty"`
	ExecutionStatus   string          `json:"executionStatus,omitempty"`
	ExecutionID       string          `json:"executionId,omitempty"`
	StepID            string          `json:"stepId,omitempty"`
	Attempt           int             `json:"attempt,omitempty"`
	MaxAttempts       int             `json:"maxAttempts,omitempty"`
	RetryAt           string          `json:"retryAt,omitempty"`
	Raw               json.RawMessage `json:"raw,omitempty"`
}

// AccountErrorSeverity returns the classified error severity for this state update.
func (u *AgentStateUpdate) AccountErrorSeverity() AccountErrorSeverity {
	if u == nil {
		return ErrorSeverityNone
	}
	if u.LastStepError != nil {
		return ClassifyAccountErrorSeverity(
			u.LastStepError.Code,
			u.LastStepError.Message,
			u.LastStepError.Type,
			u.LastStepError.Details,
			u.LastStepError.HTTPStatusCode,
		)
	}
	if u.TerminationReason != "" {
		return ClassifyAccountErrorSeverity(u.TerminationReason, "", "", "", 0)
	}
	return ErrorSeverityNone
}

// IsTOSViolation reports whether this update indicates a TOS violation or account validation block.
func (u *AgentStateUpdate) IsTOSViolation() bool {
	return u.AccountErrorSeverity() == ErrorSeverityTOSViolation
}

// IsTerminalError reports whether this update ended with a non-retryable terminal error.
func (u *AgentStateUpdate) IsTerminalError() bool {
	if u == nil {
		return false
	}
	sev := u.AccountErrorSeverity()
	return sev == ErrorSeverityQuota || sev == ErrorSeverityAuth || sev == ErrorSeverityTOSViolation || sev == ErrorSeverityTerminal
}

// IsSuccessfulCompletion reports whether the agent finished cleanly without error.
func (u *AgentStateUpdate) IsSuccessfulCompletion() bool {
	if u == nil {
		return false
	}
	if u.LastStepError != nil {
		return false
	}
	st := strings.ToUpper(strings.TrimSpace(u.Status))
	tr := strings.ToUpper(strings.TrimSpace(u.TerminationReason))
	return st == "IDLE" || st == "COMPLETED" || st == "DONE" || tr == "COMPLETED" || tr == "SUCCESS"
}

// HasRetryAt reports whether RetryAt contains a valid RFC3339 timestamp.
func (u *AgentStateUpdate) HasRetryAt() bool {
	if u == nil || strings.TrimSpace(u.RetryAt) == "" {
		return false
	}
	_, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(u.RetryAt))
	return err == nil
}

// IsRunning reports whether the agent trajectory is actively executing.
func (u *AgentStateUpdate) IsRunning() bool {
	if u == nil {
		return false
	}
	st := strings.ToUpper(strings.TrimSpace(u.Status))
	return st == "RUNNING" || st == "STEP_RUNNING" || st == "EXECUTING" || st == "IN_PROGRESS"
}

// ConnectFrame represents a single 5-byte-header Connect streaming frame.
type ConnectFrame struct {
	Flags   uint8
	Payload []byte
}

// ReadConnectFrame reads one Connect streaming envelope frame (1-byte flags + 4-byte big-endian length + payload).
func ReadConnectFrame(r io.Reader) (*ConnectFrame, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	flags := hdr[0]
	length := binary.BigEndian.Uint32(hdr[1:5])
	if length > maxConnectFrameBytes {
		return nil, errors.New("Connect frame exceeds 64 MiB")
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return nil, err
		}
	}
	return &ConnectFrame{Flags: flags, Payload: payload}, nil
}

// GetCascadeModelConfig queries LanguageServerService/GetCascadeModelConfigData.
func (c *Client) GetCascadeModelConfig(ctx context.Context) (*CascadeModelConfigData, error) {
	endpoint := languageServerServicePrefix + "/GetCascadeModelConfigData"
	statusCode, body, err := c.postJSONWithTimeout(ctx, endpoint, map[string]any{}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("GetCascadeModelConfigData returned HTTP %d", statusCode)
	}
	var data CascadeModelConfigData
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

func matchesConfigModelID(cfg ClientModelConfig, target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(cfg.ModelOrAlias.Model), t) ||
		strings.EqualFold(strings.TrimSpace(cfg.ModelID), t) ||
		strings.EqualFold(strings.TrimSpace(cfg.ModelOrAlias.Alias), t) ||
		strings.EqualFold(strings.TrimSpace(cfg.Label), t)
}

func enrichConfigFromCatalog(cfg ClientModelConfig, catalog []ClientModelConfig) ClientModelConfig {
	for _, item := range catalog {
		if matchesConfigModelID(item, cfg.ModelOrAlias.Model) || matchesConfigModelID(item, cfg.ModelID) {
			if cfg.Label == "" {
				cfg.Label = item.Label
			}
			if cfg.ModelOrAlias.Alias == "" {
				cfg.ModelOrAlias.Alias = item.ModelOrAlias.Alias
			}
			if cfg.ModelOrAlias.Model == "" {
				cfg.ModelOrAlias.Model = item.ModelOrAlias.Model
			}
			if cfg.ModelID == "" {
				cfg.ModelID = item.ModelID
			}
			break
		}
	}
	return cfg
}

// SelectActiveCascadeModelConfig selects the active model configuration from CascadeModelConfigData.
func SelectActiveCascadeModelConfig(data *CascadeModelConfigData) *ClientModelConfig {
	if data == nil {
		return nil
	}
	if data.DefaultOverrideModelConfig != nil {
		enriched := enrichConfigFromCatalog(*data.DefaultOverrideModelConfig, data.ClientModelConfigs)
		return &enriched
	}
	for _, item := range data.ClientModelConfigs {
		if (item.IsSelected || item.Selected) && !item.Disabled {
			cp := item
			return &cp
		}
	}
	for _, item := range data.ClientModelConfigs {
		if !item.Disabled {
			cp := item
			return &cp
		}
	}
	if len(data.ClientModelConfigs) > 0 {
		cp := data.ClientModelConfigs[0]
		return &cp
	}
	return nil
}

// FindCascadeModelConfig searches CascadeModelConfigData for a model matching targetID.
func FindCascadeModelConfig(data *CascadeModelConfigData, targetID string) *ClientModelConfig {
	if data == nil || strings.TrimSpace(targetID) == "" {
		return nil
	}
	for _, item := range data.ClientModelConfigs {
		if matchesConfigModelID(item, targetID) {
			cp := item
			return &cp
		}
	}
	if data.DefaultOverrideModelConfig != nil && matchesConfigModelID(*data.DefaultOverrideModelConfig, targetID) {
		enriched := enrichConfigFromCatalog(*data.DefaultOverrideModelConfig, data.ClientModelConfigs)
		return &enriched
	}
	return nil
}

// ResolveModelByIDWithAlias resolves a model ID to its canonical ID, alias, and label via LS catalog.
func (c *Client) ResolveModelByIDWithAlias(ctx context.Context, modelID string) (string, string, string, error) {
	data, err := c.GetCascadeModelConfig(ctx)
	if err != nil {
		return modelID, "", "", err
	}
	found := FindCascadeModelConfig(data, modelID)
	if found == nil {
		return modelID, "", "", nil
	}
	id := strings.TrimSpace(found.ModelOrAlias.Model)
	if id == "" {
		id = strings.TrimSpace(found.ModelID)
	}
	if id == "" {
		id = modelID
	}
	return id, found.EffectiveAlias(), strings.TrimSpace(found.Label), nil
}

// ResolveActiveModelWithAlias resolves the currently active model ID, alias, and label via LS catalog.
func (c *Client) ResolveActiveModelWithAlias(ctx context.Context) (string, string, string, error) {
	data, err := c.GetCascadeModelConfig(ctx)
	if err != nil {
		return "", "", "", err
	}
	sel := SelectActiveCascadeModelConfig(data)
	if sel == nil {
		return "", "", "", errors.New("no active cascade model found")
	}
	id := strings.TrimSpace(sel.ModelOrAlias.Model)
	if id == "" {
		id = strings.TrimSpace(sel.ModelID)
	}
	return id, sel.EffectiveAlias(), strings.TrimSpace(sel.Label), nil
}

// SendEmptyItemsRetry sends an empty-items retry payload to resume a stalled cascade conversation.
func (c *Client) SendEmptyItemsRetry(ctx context.Context, cascadeID, modelID string) error {
	payload := SendCascadeMessagePayload{
		CascadeID: cascadeID,
		Items:     []CascadeMessageItem{},
	}
	if strings.TrimSpace(modelID) != "" {
		payload.CascadeConfig = CascadeConfig{
			PlannerConfig: PlannerConfig{
				PlanModel: modelID,
				RequestedModel: map[string]string{
					"model": modelID,
				},
			},
		}
	}
	return c.SendUserCascadeMessage(ctx, payload)
}

// StreamAgentStateUpdates opens a Connect server-streaming RPC to StreamAgentStateUpdates for conversationID.
func (c *Client) StreamAgentStateUpdates(ctx context.Context, conversationID string, onUpdate func(*AgentStateUpdate) bool) error {
	if err := c.validate(); err != nil {
		return err
	}
	reqBody, err := json.Marshal(map[string]any{
		"conversationId": conversationID,
	})
	if err != nil {
		return err
	}
	var framed bytes.Buffer
	var hdr [5]byte
	hdr[0] = 0x00
	binary.BigEndian.PutUint32(hdr[1:5], uint32(len(reqBody)))
	framed.Write(hdr[:])
	framed.Write(reqBody)

	endpoint := languageServerServicePrefix + "/StreamAgentStateUpdates"
	fullURL := fmt.Sprintf("%s%s", c.info.BaseURL(), endpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, &framed)
	if err != nil {
		return fmt.Errorf("failed creating request for %s: %w", endpoint, err)
	}
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	if c.info.CSRFToken != "" {
		req.Header.Set("X-Csrf-Token", c.info.CSRFToken)
		req.Header.Set("x-codeium-csrf-token", c.info.CSRFToken)
	}

	streamClient := &http.Client{}
	resp, err := streamClient.Do(req)
	if err != nil {
		return fmt.Errorf("StreamAgentStateUpdates request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("StreamAgentStateUpdates returned HTTP %d", resp.StatusCode)
	}
	return decodeAgentStateStream(resp.Body, onUpdate)
}
