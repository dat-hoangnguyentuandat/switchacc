package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type rawAvailableModelEntry struct {
	DisplayName     string `json:"displayName"`
	SupportsImages  bool   `json:"supportsImages"`
	ThinkingBudget  int    `json:"thinkingBudget"`
	Recommended     bool   `json:"recommended"`
	MaxTokens       int    `json:"maxTokens"`
	MaxOutputTokens int    `json:"maxOutputTokens"`
	QuotaInfo       *struct {
		RemainingFraction *float64        `json:"remainingFraction"`
		ResetTime         json.RawMessage `json:"resetTime"`
		IsExhausted       *bool           `json:"isExhausted"`
	} `json:"quotaInfo"`
}

type rawAvailableModelsResponse struct {
	Models map[string]rawAvailableModelEntry `json:"models"`
}

func (c *QuotaClient) fetchAvailableModels(ctx context.Context, accessToken string, ccCtx *CloudCodeContext) ([]ModelQuotaItem, error) {
	if c == nil {
		return nil, errors.New("quota client is nil")
	}
	endpoint := c.AvailableModelsEndpoint(ccCtx)
	payload := map[string]any{}
	if ccCtx != nil && strings.TrimSpace(ccCtx.ProjectID) != "" {
		payload["project"] = strings.TrimSpace(ccCtx.ProjectID)
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	delay := c.retryDelay
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}
	var respBody []byte
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, err
		}
		c.applyCloudCodeHeaders(req, accessToken, c.UserAgent(), ccCtx)
		resp, err := c.httpClient.Do(req)
		if err == nil {
			respBody, err = io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			_ = resp.Body.Close()
			if err == nil {
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					break
				}
				err = fmt.Errorf("fetchAvailableModels returned HTTP %d", resp.StatusCode)
				if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
					return nil, err
				}
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt >= 3 {
			return nil, err
		}
		timer := time.NewTimer(time.Duration(attempt) * delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	var parsed rawAvailableModelsResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}

	items := make([]ModelQuotaItem, 0, len(parsed.Models))
	for name, entry := range parsed.Models {
		item := ModelQuotaItem{
			Name:            name,
			DisplayName:     strings.TrimSpace(entry.DisplayName),
			SupportsImages:  entry.SupportsImages,
			ThinkingBudget:  entry.ThinkingBudget,
			Recommended:     entry.Recommended,
			MaxTokens:       entry.MaxTokens,
			MaxOutputTokens: entry.MaxOutputTokens,
		}
		if entry.QuotaInfo == nil {
			item.QuotaInfoMissing = true
		} else {
			if entry.QuotaInfo.IsExhausted != nil && *entry.QuotaInfo.IsExhausted {
				item.IsQuotaExhausted = true
			}
			if entry.QuotaInfo.RemainingFraction != nil {
				f := *entry.QuotaInfo.RemainingFraction
				if f < 0 {
					f = 0
				}
				if f > 1 {
					f = 1
				}
				item.RemainingFraction = &f
				item.Percentage = int(f*100 + 0.5)
			} else if !item.IsQuotaExhausted {
				item.Proto3ZeroInferred = true
			}
			rt := parseResetTime(entry.QuotaInfo.ResetTime)
			if !rt.IsZero() {
				item.ResetTime = rt.UTC().Format(time.RFC3339)
			}
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})
	return items, nil
}
