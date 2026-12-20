package telemetry

import (
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode"

	"switchacc/internal/engines/antigravity/model"
)

type rawBucketInfo struct {
	RemainingFraction      *float64        `json:"remainingFraction"`
	RemainingFractionSnake *float64        `json:"remaining_fraction"`
	RemainingPercentage    *float64        `json:"remaining_percentage"`
	RemainingPctCamel      *float64        `json:"remainingPercentage"`
	RemainingAmount        *int64          `json:"remainingAmount"`
	RemainingAmountSnake   *int64          `json:"remaining_amount"`
	ResetTimeRaw           json.RawMessage `json:"resetTime"`
	ResetTimeSnakeRaw      json.RawMessage `json:"reset_time"`
	TokenType              string          `json:"tokenType"`
	TokenTypeSnake         string          `json:"token_type"`
	ModelID                string          `json:"modelId"`
	ModelIDSnake           string          `json:"model_id"`
	BucketName             string          `json:"bucket_name"`
	BucketNameCamel        string          `json:"bucketName"`
	Disabled               *bool           `json:"disabled,omitempty"`
	DisabledSnake          *bool           `json:"disabled_snake,omitempty"`
}

type rawQuotaResponse struct {
	Buckets      []rawBucketInfo `json:"buckets"`
	QuotaBuckets []rawBucketInfo `json:"quota_buckets"`
	QuotaCamel   []rawBucketInfo `json:"quotaBuckets"`
}

var (
	fiveHourWindowTokens = map[string]struct{}{
		"5h": {}, "5hour": {}, "5hours": {}, "short": {},
	}
	weeklyWindowTokens = map[string]struct{}{
		"weekly": {}, "week": {}, "7d": {}, "7day": {}, "7days": {},
	}
)

func parseResetTime(raw json.RawMessage) time.Time {
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}
	}
	var strVal string
	if err := json.Unmarshal(raw, &strVal); err == nil {
		s := strings.TrimSpace(strVal)
		if s == "" {
			return time.Time{}
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z"} {
			if t, perr := time.Parse(layout, s); perr == nil {
				return t
			}
		}
		return time.Time{}
	}
	var numVal float64
	if err := json.Unmarshal(raw, &numVal); err == nil && numVal > 0 {
		if numVal > 1e12 {
			return time.UnixMilli(int64(numVal)).UTC()
		}
		return time.Unix(int64(numVal), 0).UTC()
	}
	var obj struct {
		Seconds int64 `json:"seconds"`
		Nanos   int64 `json:"nanos"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.Seconds > 0 {
		return time.Unix(obj.Seconds, obj.Nanos).UTC()
	}
	return time.Time{}
}

func (r *rawBucketInfo) toModelQuotaBucket() ModelQuotaBucket {
	if r == nil {
		return ModelQuotaBucket{}
	}
	b := ModelQuotaBucket{
		ModelID:   strings.TrimSpace(r.ModelID),
		TokenType: strings.TrimSpace(r.TokenType),
	}
	if b.ModelID == "" {
		b.ModelID = strings.TrimSpace(r.ModelIDSnake)
	}
	if b.ModelID == "" {
		b.ModelID = strings.TrimSpace(r.BucketName)
	}
	if b.ModelID == "" {
		b.ModelID = strings.TrimSpace(r.BucketNameCamel)
	}
	if b.TokenType == "" {
		b.TokenType = strings.TrimSpace(r.TokenTypeSnake)
	}

	var frac *float64
	switch {
	case r.RemainingFraction != nil:
		frac = r.RemainingFraction
	case r.RemainingFractionSnake != nil:
		frac = r.RemainingFractionSnake
	case r.RemainingPercentage != nil:
		v := *r.RemainingPercentage / 100.0
		frac = &v
	case r.RemainingPctCamel != nil:
		v := *r.RemainingPctCamel / 100.0
		frac = &v
	}
	if frac != nil {
		f := *frac
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			f = 0
		}
		if f > 1 {
			f = 1
		}
		b.RemainingFraction = f
	} else {
		b.Proto3ZeroInferred = true
	}

	if r.RemainingAmount != nil {
		b.RemainingAmount = *r.RemainingAmount
	} else if r.RemainingAmountSnake != nil {
		b.RemainingAmount = *r.RemainingAmountSnake
	}

	b.ResetTime = parseResetTime(r.ResetTimeRaw)
	if b.ResetTime.IsZero() {
		b.ResetTime = parseResetTime(r.ResetTimeSnakeRaw)
	}

	if r.Disabled != nil && *r.Disabled {
		b.Disabled = true
	} else if r.DisabledSnake != nil && *r.DisabledSnake {
		b.Disabled = true
	}
	return b
}

func classifyBucketCycleWindow(b ModelQuotaBucket, now time.Time) string {
	tokenize := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
	}
	for _, field := range []string{b.ModelID, b.TokenType} {
		for _, tok := range tokenize(field) {
			if _, ok := weeklyWindowTokens[tok]; ok {
				return "weekly"
			}
			if _, ok := fiveHourWindowTokens[tok]; ok {
				return "5h"
			}
		}
	}
	if !b.ResetTime.IsZero() {
		delta := b.ResetTime.Sub(now)
		if delta > 24*time.Hour {
			return "weekly"
		}
		if delta > 0 {
			return "5h"
		}
	}
	return "5h"
}

func extractBucketFallbackToken(b ModelQuotaBucket) string {
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(b.ModelID)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "_")
}

func extractModelItemExtensionToken(item ModelQuotaItem) string {
	pool := model.ResolveQuotaPool(item.Name, "", item.DisplayName, "")
	if pool == model.QuotaPoolClaude || pool == model.QuotaPoolGemini {
		return ""
	}
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(item.Name)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "_")
}

// AggregateBuckets aggregates raw quota buckets into canonical Claude and Gemini ModelQuotaBuckets.
func AggregateBuckets(rawBuckets []ModelQuotaBucket) (claude ModelQuotaBucket, gemini ModelQuotaBucket, earliestReset time.Time) {
	now := time.Now()
	hasClaude := false
	hasGemini := false

	merge := func(dst *ModelQuotaBucket, initialized *bool, src ModelQuotaBucket) {
		if !*initialized {
			*dst = src
			*initialized = true
		} else if src.RemainingFraction < dst.RemainingFraction {
			dst.RemainingFraction = src.RemainingFraction
			if !src.ResetTime.IsZero() {
				dst.ResetTime = src.ResetTime
			}
		}
		win := classifyBucketCycleWindow(src, now)
		if win == "weekly" {
			if dst.WeeklyReset.IsZero() || src.RemainingFraction < dst.WeeklyFraction {
				dst.WeeklyFraction = src.RemainingFraction
				dst.WeeklyReset = src.ResetTime
				dst.WeeklyDisabled = src.Disabled
			}
		} else {
			if dst.FiveHourReset.IsZero() || src.RemainingFraction < dst.FiveHourFraction {
				dst.FiveHourFraction = src.RemainingFraction
				dst.FiveHourReset = src.ResetTime
				dst.FiveHourDisabled = src.Disabled
			}
		}
		if !src.ResetTime.IsZero() && (earliestReset.IsZero() || src.ResetTime.Before(earliestReset)) {
			earliestReset = src.ResetTime
		}
	}

	for _, b := range rawBuckets {
		pool := model.ResolveQuotaPool(b.ModelID, "", "", b.TokenType)
		switch pool {
		case model.QuotaPoolClaude:
			merge(&claude, &hasClaude, b)
		case model.QuotaPoolGemini:
			merge(&gemini, &hasGemini, b)
		}
	}
	return claude, gemini, earliestReset
}

// ExtractExtensionBuckets extracts non-Claude, non-Gemini extension model quota buckets.
func ExtractExtensionBuckets(rawBuckets []ModelQuotaBucket, models []ModelQuotaItem) map[string]ModelQuotaBucket {
	out := make(map[string]ModelQuotaBucket)
	for _, b := range rawBuckets {
		pool := model.ResolveQuotaPool(b.ModelID, "", "", b.TokenType)
		if pool == model.QuotaPoolClaude || pool == model.QuotaPoolGemini {
			continue
		}
		tok := extractBucketFallbackToken(b)
		if tok == "" || IsSummaryBucketName(tok) {
			continue
		}
		out[tok] = b
	}
	for _, item := range models {
		tok := extractModelItemExtensionToken(item)
		if tok == "" || IsSummaryBucketName(tok) {
			continue
		}
		if _, exists := out[tok]; !exists {
			var rt time.Time
			if item.ResetTime != "" {
				rt, _ = time.Parse(time.RFC3339Nano, item.ResetTime)
			}
			out[tok] = ModelQuotaBucket{
				ModelID:           item.Name,
				RemainingFraction: item.EffectiveFraction(),
				ResetTime:         rt,
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
