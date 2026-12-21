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
	windowNames          = strings.NewReplacer("five-hour", "5h", "five_hour", "5h", "5-hour", "5h", "5_hour", "5h", "7-day", "7d", "7_day", "7d")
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

func explicitWindow(b ModelQuotaBucket) string {
	var short, week, has5h bool
	for _, field := range []string{b.ModelID, b.TokenType} {
		name := strings.ToLower(strings.TrimSpace(field))
		name = windowNames.Replace(name)
		for _, tok := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if _, ok := weeklyWindowTokens[tok]; ok || tok == "wt" {
				week = true
			}
			if _, ok := fiveHourWindowTokens[tok]; ok {
				short = true
			}
			has5h = has5h || tok == "5h"
		}
	}
	if week && !has5h {
		return "weekly"
	}
	if short {
		return "5h"
	}
	return ""
}

func classifyBucketCycleWindow(b ModelQuotaBucket, now time.Time) string {
	if window := explicitWindow(b); window != "" {
		return window
	}
	delta := b.ResetTime.Sub(now)
	switch {
	case delta > 0 && delta <= 12*time.Hour:
		return "5h"
	case delta > 24*time.Hour:
		return "weekly"
	default:
		return ""
	}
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

// Explicit family windows take precedence over inferred windows regardless of wire order.
type familyQuota struct {
	bucket              ModelQuotaBucket
	shortRank, weekRank int
	overall             bool
}

func (f *familyQuota) add(src ModelQuotaBucket, now time.Time) {
	b := &f.bucket
	if b.ModelID == "" {
		*b = src
	}
	win := classifyBucketCycleWindow(src, now)
	rank := 1
	if explicitWindow(src) != "" {
		rank = 2
	}
	apply := func(short bool, frac float64, reset time.Time, disabled bool, priority int) {
		value, rt, flag, known, prev := &b.WeeklyFraction, &b.WeeklyReset, &b.WeeklyDisabled, &b.WeeklyKnown, &f.weekRank
		if short {
			value, rt, flag, known, prev = &b.FiveHourFraction, &b.FiveHourReset, &b.FiveHourDisabled, &b.FiveHourKnown, &f.shortRank
		}
		if priority < *prev || (priority == *prev && (frac > *value || (frac == *value && !rt.IsZero() && (reset.IsZero() || !reset.Before(*rt))))) {
			return
		}
		*value, *rt, *flag, *known, *prev = frac, reset, disabled, true, priority
	}
	if src.FiveHourKnown || src.WeeklyKnown {
		if src.FiveHourKnown {
			rt := src.FiveHourReset
			if rt.IsZero() && win != "weekly" {
				rt = src.ResetTime
			}
			apply(true, src.FiveHourFraction, rt, src.Disabled || src.FiveHourDisabled, 2)
		}
		if src.WeeklyKnown {
			rt := src.WeeklyReset
			if rt.IsZero() && win != "5h" {
				rt = src.ResetTime
			}
			apply(false, src.WeeklyFraction, rt, src.Disabled || src.WeeklyDisabled, 2)
		}
	} else if win != "" {
		apply(win == "5h", src.RemainingFraction, src.ResetTime, src.Disabled, rank)
	} else if !f.overall || src.RemainingFraction < b.RemainingFraction {
		f.overall = true
		b.RemainingFraction, b.ResetTime = src.RemainingFraction, src.ResetTime
	}
}

func (f *familyQuota) result() ModelQuotaBucket {
	b := f.bucket
	if !b.HasFiveHour() && !b.HasWeekly() {
		return b
	}
	b.Disabled = (!b.HasFiveHour() || b.FiveHourDisabled) && (!b.HasWeekly() || b.WeeklyDisabled)
	if b.HasFiveHour() && !b.FiveHourDisabled && (!b.HasWeekly() || b.WeeklyDisabled || b.FiveHourFraction <= b.WeeklyFraction) {
		b.RemainingFraction, b.ResetTime = b.FiveHourFraction, b.FiveHourReset
	} else {
		b.RemainingFraction, b.ResetTime = b.WeeklyFraction, b.WeeklyReset
	}
	return b
}

func AggregateBuckets(rawBuckets []ModelQuotaBucket) (claude ModelQuotaBucket, gemini ModelQuotaBucket, earliestReset time.Time) {
	now := time.Now()
	var cl, gem familyQuota
	for _, b := range rawBuckets {
		switch model.ResolveQuotaPool(b.ModelID, "", "", b.TokenType) {
		case model.QuotaPoolClaude:
			cl.add(b, now)
		case model.QuotaPoolGemini:
			gem.add(b, now)
		}
	}
	claude, gemini = cl.result(), gem.result()
	for _, b := range []ModelQuotaBucket{claude, gemini} {
		for _, rt := range []time.Time{b.ResetTime, b.FiveHourReset, b.WeeklyReset} {
			if !rt.IsZero() && (earliestReset.IsZero() || rt.Before(earliestReset)) {
				earliestReset = rt
			}
		}
	}
	return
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
