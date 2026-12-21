package telemetry

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/model"
)

type rawQuotaBucket struct {
	RemainingFraction      *float64        `json:"remainingFraction"`
	RemainingFractionSnake *float64        `json:"remaining_fraction"`
	RemainingPercentage    *float64        `json:"remainingPercentage"`
	RemainingPercentageSnk *float64        `json:"remaining_percentage"`
	RemainingAmount        *int64          `json:"remainingAmount"`
	RemainingAmountSnake   *int64          `json:"remaining_amount"`
	FiveHourFraction       *float64        `json:"fiveHourFraction"`
	FiveHourFractionSnake  *float64        `json:"five_hour_fraction"`
	WeeklyFraction         *float64        `json:"weeklyFraction"`
	WeeklyFractionSnake    *float64        `json:"weekly_fraction"`
	ResetTime              json.RawMessage `json:"resetTime"`
	ResetTimeSnake         json.RawMessage `json:"reset_time"`
	Window                 string          `json:"window"`
	TokenType              string          `json:"tokenType"`
	TokenTypeSnake         string          `json:"token_type"`
	BucketID               string          `json:"bucketId"`
	BucketName             string          `json:"bucketName"`
	BucketNameSnake        string          `json:"bucket_name"`
	ModelID                string          `json:"modelId"`
	ModelIDSnake           string          `json:"model_id"`
	Label                  string          `json:"label"`
	Disabled               *bool           `json:"disabled"`
}

type rawQuotaGroup struct {
	DisplayName string           `json:"displayName"`
	Description string           `json:"description"`
	Buckets     []rawQuotaBucket `json:"buckets"`
}

type rawQuotaSummaryBody struct {
	Groups            []rawQuotaGroup  `json:"groups"`
	Buckets           []rawQuotaBucket `json:"buckets"`
	QuotaBuckets      []rawQuotaBucket `json:"quotaBuckets"`
	QuotaBucketsSnake []rawQuotaBucket `json:"quota_buckets"`
}

type rawQuotaSummaryResponse struct {
	Response          rawQuotaSummaryBody `json:"response"`
	Groups            []rawQuotaGroup     `json:"groups"`
	Buckets           []rawQuotaBucket    `json:"buckets"`
	QuotaBuckets      []rawQuotaBucket    `json:"quotaBuckets"`
	QuotaBucketsSnake []rawQuotaBucket    `json:"quota_buckets"`
}

func clampFraction(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func decodeSummaryBucket(rb rawQuotaBucket, groupDisplayName string) (ModelQuotaBucket, ModelQuotaItem) {
	var fracPtr *float64
	switch {
	case rb.RemainingFraction != nil:
		v := clampFraction(*rb.RemainingFraction)
		fracPtr = &v
	case rb.RemainingFractionSnake != nil:
		v := clampFraction(*rb.RemainingFractionSnake)
		fracPtr = &v
	case rb.RemainingPercentage != nil:
		v := clampFraction(*rb.RemainingPercentage / 100.0)
		fracPtr = &v
	case rb.RemainingPercentageSnk != nil:
		v := clampFraction(*rb.RemainingPercentageSnk / 100.0)
		fracPtr = &v
	}

	var fiveHourFrac *float64
	if rb.FiveHourFraction != nil {
		v := clampFraction(*rb.FiveHourFraction)
		fiveHourFrac = &v
	} else if rb.FiveHourFractionSnake != nil {
		v := clampFraction(*rb.FiveHourFractionSnake)
		fiveHourFrac = &v
	}

	var weeklyFrac *float64
	if rb.WeeklyFraction != nil {
		v := clampFraction(*rb.WeeklyFraction)
		weeklyFrac = &v
	} else if rb.WeeklyFractionSnake != nil {
		v := clampFraction(*rb.WeeklyFractionSnake)
		weeklyFrac = &v
	}

	frac := 0.0
	inferredZero := false
	if fracPtr != nil {
		frac = *fracPtr
	} else if fiveHourFrac != nil || weeklyFrac != nil {
		switch {
		case fiveHourFrac != nil && weeklyFrac != nil:
			frac = math.Min(*fiveHourFrac, *weeklyFrac)
		case fiveHourFrac != nil:
			frac = *fiveHourFrac
		default:
			frac = *weeklyFrac
		}
	} else {
		inferredZero = true
	}

	rt := parseResetTime(rb.ResetTime)
	if rt.IsZero() {
		rt = parseResetTime(rb.ResetTimeSnake)
	}

	label := firstNonEmptyString(rb.Label, groupDisplayName)
	bucketID := firstNonEmptyString(rb.BucketID, rb.BucketName, rb.BucketNameSnake, rb.ModelID, rb.ModelIDSnake, label)
	if label == "" {
		label = bucketID
	}
	window := firstNonEmptyString(rb.Window, rb.TokenType, rb.TokenTypeSnake)
	if model.ResolveQuotaPool(bucketID, "", "", window) == model.QuotaPoolUnknown {
		if family := model.ResolveQuotaPool(rb.ModelID, rb.ModelIDSnake, label, groupDisplayName); family != model.QuotaPoolUnknown {
			bucketID = family + "-" + bucketID
		}
	}
	disabled := rb.Disabled != nil && *rb.Disabled

	var remainingAmount int64
	if rb.RemainingAmount != nil {
		remainingAmount = *rb.RemainingAmount
	} else if rb.RemainingAmountSnake != nil {
		remainingAmount = *rb.RemainingAmountSnake
	}

	b := ModelQuotaBucket{
		ModelID:            bucketID,
		RemainingFraction:  frac,
		RemainingAmount:    remainingAmount,
		ResetTime:          rt,
		TokenType:          window,
		Disabled:           disabled,
		Proto3ZeroInferred: inferredZero,
	}
	if fiveHourFrac != nil {
		b.FiveHourKnown = true
		b.FiveHourFraction = *fiveHourFrac
	}
	if weeklyFrac != nil {
		b.WeeklyKnown = true
		b.WeeklyFraction = *weeklyFrac
	}

	if disabled {
		switch classifyBucketCycleWindow(b, time.Now()) {
		case "5h":
			b.FiveHourDisabled = true
		case "weekly":
			b.WeeklyDisabled = true
		}
	}
	fCopy := frac
	rtStr := ""
	if !rt.IsZero() {
		rtStr = rt.UTC().Format(time.RFC3339)
	}
	item := ModelQuotaItem{
		Name:               bucketID,
		DisplayName:        label,
		Percentage:         int(frac*100 + 0.5),
		RemainingFraction:  &fCopy,
		ResetTime:          rtStr,
		IsQuotaExhausted:   frac <= 0 && !inferredZero,
		Proto3ZeroInferred: inferredZero,
	}
	return b, item
}

// ParseQuotaSummaryWithBuckets parses retrieveUserQuotaSummary (and legacy retrieveUserQuota) JSON into ModelQuotaBuckets and ModelQuotaItems.
func ParseQuotaSummaryWithBuckets(body []byte) ([]ModelQuotaBucket, []ModelQuotaItem, error) {
	var resp rawQuotaSummaryResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, nil, err
	}

	groups := resp.Response.Groups
	if len(groups) == 0 {
		groups = resp.Groups
	}

	flatBuckets := make([]rawQuotaBucket, 0,
		len(resp.Response.Buckets)+len(resp.Response.QuotaBuckets)+len(resp.Response.QuotaBucketsSnake)+
			len(resp.Buckets)+len(resp.QuotaBuckets)+len(resp.QuotaBucketsSnake))
	flatBuckets = append(flatBuckets, resp.Response.Buckets...)
	flatBuckets = append(flatBuckets, resp.Response.QuotaBuckets...)
	flatBuckets = append(flatBuckets, resp.Response.QuotaBucketsSnake...)
	flatBuckets = append(flatBuckets, resp.Buckets...)
	flatBuckets = append(flatBuckets, resp.QuotaBuckets...)
	flatBuckets = append(flatBuckets, resp.QuotaBucketsSnake...)

	buckets := make([]ModelQuotaBucket, 0, len(groups)*2+len(flatBuckets))
	items := make([]ModelQuotaItem, 0, len(groups)*2+len(flatBuckets))

	for _, g := range groups {
		gName := strings.TrimSpace(g.DisplayName)
		for _, rb := range g.Buckets {
			b, item := decodeSummaryBucket(rb, gName)
			buckets = append(buckets, b)
			items = append(items, item)
		}
	}

	for _, rb := range flatBuckets {
		b, item := decodeSummaryBucket(rb, "")
		buckets = append(buckets, b)
		items = append(items, item)
	}

	return buckets, items, nil
}
