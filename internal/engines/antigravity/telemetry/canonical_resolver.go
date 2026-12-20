package telemetry

import (
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/model"
)

func modelItemFractionAndReset(item ModelQuotaItem) (float64, time.Time) {
	frac := item.EffectiveFraction()
	var rt time.Time
	if strings.TrimSpace(item.ResetTime) != "" {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if parsed, err := time.Parse(layout, strings.TrimSpace(item.ResetTime)); err == nil {
				rt = parsed
				break
			}
		}
	}
	return frac, rt
}

func findBestFreeWeeklyItem(items []ModelQuotaItem, pool string) (ModelQuotaItem, bool) {
	var best ModelQuotaItem
	found := false
	for _, item := range items {
		if item.QuotaInfoMissing || (item.RemainingFraction == nil && !item.IsQuotaExhausted) {
			continue
		}
		if model.ResolveQuotaPool(item.Name, "", item.DisplayName, "") != pool {
			continue
		}
		if !found || item.EffectiveFraction() < best.EffectiveFraction() {
			best = item
			found = true
		}
	}
	return best, found
}

func appendQuotaSummaryModels(existing []ModelQuotaItem, summaryItems []ModelQuotaItem) []ModelQuotaItem {
	if len(summaryItems) == 0 {
		return existing
	}
	seen := make(map[string]struct{}, len(existing))
	for _, it := range existing {
		seen[strings.ToLower(strings.TrimSpace(it.Name))] = struct{}{}
	}
	out := append([]ModelQuotaItem(nil), existing...)
	for _, si := range summaryItems {
		k := strings.ToLower(strings.TrimSpace(si.Name))
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, si)
	}
	return out
}

func applyCanonicalRawBucket(dst *ModelQuotaBucket, src ModelQuotaBucket, now time.Time) {
	if dst == nil {
		return
	}
	win := classifyBucketCycleWindow(src, now)
	if win == "weekly" {
		dst.WeeklyFraction = src.RemainingFraction
		dst.WeeklyReset = src.ResetTime
		dst.WeeklyDisabled = src.Disabled
	} else {
		dst.FiveHourFraction = src.RemainingFraction
		dst.FiveHourReset = src.ResetTime
		dst.FiveHourDisabled = src.Disabled
	}
	if dst.ModelID == "" {
		dst.ModelID = src.ModelID
	}
	if src.RemainingFraction < dst.RemainingFraction || dst.ResetTime.IsZero() {
		dst.RemainingFraction = src.RemainingFraction
		dst.ResetTime = src.ResetTime
	}
	if src.Disabled {
		dst.Disabled = true
	}
}

func applyFallbackRawBucket(dst *ModelQuotaBucket, src ModelQuotaBucket) {
	if dst == nil {
		return
	}
	if dst.ModelID == "" {
		*dst = src
		return
	}
	if src.RemainingFraction < dst.RemainingFraction {
		dst.RemainingFraction = src.RemainingFraction
		if !src.ResetTime.IsZero() {
			dst.ResetTime = src.ResetTime
		}
	}
}

func applySummaryBucketToFamily(dst *ModelQuotaBucket, src ModelQuotaBucket, now time.Time) {
	applyCanonicalRawBucket(dst, src, now)
}

func recomputeQuotaStatus(data *AccountQuotaData) {
	if data == nil {
		return
	}
	if data.TosBlocked {
		data.Status = QuotaStatusTosBlocked
		return
	}
	if data.IsForbidden {
		data.Status = QuotaStatusForbidden
		return
	}
	if data.QuotaError != nil && data.QuotaError.Code == 401 {
		data.Status = QuotaStatusUnauthorized
		return
	}
	if data.Status == QuotaStatusDisabled {
		return
	}
	if data.Claude.RemainingFraction <= 0 && data.Gemini.RemainingFraction <= 0 && len(data.RawBuckets) > 0 {
		data.Status = QuotaStatusDepleted
		return
	}
	if data.ErrorMessage != "" && len(data.RawBuckets) == 0 && len(data.Models) == 0 {
		data.Status = QuotaStatusError
		return
	}
	data.Status = QuotaStatusHealthy
}

// ResolveCanonicalBuckets reconciles raw buckets, summary buckets, and model items into canonical Claude/Gemini buckets.
func ResolveCanonicalBuckets(data *AccountQuotaData) {
	if data == nil {
		return
	}
	now := time.Now()
	if len(data.RawBuckets) > 0 {
		claude, gemini, earliest := AggregateBuckets(data.RawBuckets)
		if claude.ModelID != "" {
			data.Claude = claude
		}
		if gemini.ModelID != "" {
			data.Gemini = gemini
		}
		if !earliest.IsZero() {
			data.ResetTime = earliest
		}
	}

	if data.Claude.ModelID == "" {
		if best, ok := findBestFreeWeeklyItem(data.Models, model.QuotaPoolClaude); ok {
			frac, rt := modelItemFractionAndReset(best)
			data.Claude = ModelQuotaBucket{
				ModelID:           best.Name,
				RemainingFraction: frac,
				FiveHourFraction:  frac,
				FiveHourReset:     rt,
				WeeklyFraction:    frac,
				WeeklyReset:       rt,
				ResetTime:         rt,
			}
		}
	}
	if data.Gemini.ModelID == "" {
		if best, ok := findBestFreeWeeklyItem(data.Models, model.QuotaPoolGemini); ok {
			frac, rt := modelItemFractionAndReset(best)
			data.Gemini = ModelQuotaBucket{
				ModelID:           best.Name,
				RemainingFraction: frac,
				FiveHourFraction:  frac,
				FiveHourReset:     rt,
				WeeklyFraction:    frac,
				WeeklyReset:       rt,
				ResetTime:         rt,
			}
		}
	}

	for _, b := range data.RawBuckets {
		pool := model.ResolveQuotaPool(b.ModelID, "", "", b.TokenType)
		switch pool {
		case model.QuotaPoolClaude:
			applySummaryBucketToFamily(&data.Claude, b, now)
		case model.QuotaPoolGemini:
			applySummaryBucketToFamily(&data.Gemini, b, now)
		}
	}

	data.ExtensionBuckets = ExtractExtensionBuckets(data.RawBuckets, data.Models)
	recomputeQuotaStatus(data)
}
