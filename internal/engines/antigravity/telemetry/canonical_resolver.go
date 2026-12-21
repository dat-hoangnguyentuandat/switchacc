package telemetry

import (
	"math"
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
		if item.QuotaInfoMissing || (item.RemainingFraction == nil && !item.IsQuotaExhausted && !item.Proto3ZeroInferred && item.Percentage <= 0) {
			continue
		}
		if model.ResolveQuotaPool(item.Name, "", item.DisplayName, "") != pool {
			continue
		}
		if explicitWindow(ModelQuotaBucket{ModelID: item.Name}) == "5h" {
			continue
		}
		if !found || preferWeeklyItem(item, best) {
			best = item
			found = true
		}
	}
	return best, found
}

func preferWeeklyItem(item, best ModelQuotaItem) bool {
	a, ar := modelItemFractionAndReset(item)
	b, br := modelItemFractionAndReset(best)
	if math.Abs(a-b) > 0.0001 {
		return a < b
	}
	if ar.Sub(br) > time.Hour || br.Sub(ar) > time.Hour {
		return ar.After(br)
	}
	ah, bh := strings.Contains(strings.ToLower(item.Name), "high"), strings.Contains(strings.ToLower(best.Name), "high")
	if ah != bh {
		return ah
	}
	return item.Name < best.Name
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

// Keep the display level separate from the transport/authentication status.
func quotaLevel(claude, gemini ModelQuotaBucket) string {
	cl, gem := claude.RemainingFraction, gemini.RemainingFraction
	if claude.ModelID == "" || claude.Disabled {
		cl = -1
	}
	if gemini.ModelID == "" || gemini.Disabled {
		gem = -1
	}
	if cl < 0 && gem < 0 {
		return ""
	}
	low := func(c, g bool) string {
		if c && gem >= 0 && !g {
			return "Low Claude"
		}
		if g && cl >= 0 && !c {
			return "Low Gemini"
		}
		return "Low"
	}
	if (cl >= 0 && cl < 0.15) || (gem >= 0 && gem < 0.15) {
		if cl >= 0 && cl < 0.15 && gem >= 0 && gem < 0.15 {
			return "Depleted"
		}
		return low(cl >= 0 && cl < 0.15, gem >= 0 && gem < 0.15)
	}
	if (cl >= 0 && cl <= 0.5) || (gem >= 0 && gem <= 0.5) {
		return low(cl >= 0 && cl <= 0.5, gem >= 0 && gem <= 0.5)
	}
	if (cl < 0 || cl >= 1) && (gem < 0 || gem >= 1) {
		return "Pristine"
	}
	return "Plentiful"
}

func recomputeQuotaStatus(data *AccountQuotaData) {
	if data == nil {
		return
	}
	data.QuotaLevel = quotaLevel(data.Claude, data.Gemini)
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
	if data.QuotaLevel == "Depleted" || (data.QuotaLevel != "" && data.Claude.RemainingFraction <= 0 && data.Gemini.RemainingFraction <= 0) {
		data.Status = QuotaStatusDepleted
		return
	}
	if (data.ErrorMessage != "" || data.QuotaSummaryStale) && len(data.RawBuckets) == 0 && len(data.Models) == 0 {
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

	// FREE model data describes the weekly limit. Do not synthesize a 5h limit from it.
	for _, family := range []struct {
		pool string
		b    *ModelQuotaBucket
	}{{model.QuotaPoolClaude, &data.Claude}, {model.QuotaPoolGemini, &data.Gemini}} {
		b := family.b
		if b.HasWeekly() || (b.ModelID != "" && NormalizeTier(data.Tier) != TierFree) {
			continue
		}
		best, ok := findBestFreeWeeklyItem(data.Models, family.pool)
		if !ok {
			continue
		}
		frac, rt := modelItemFractionAndReset(best)
		b.WeeklyKnown, b.WeeklyFraction, b.WeeklyReset = true, frac, rt
		if b.ModelID == "" || !b.HasFiveHour() || b.FiveHourDisabled || frac < b.RemainingFraction {
			b.RemainingFraction, b.ResetTime = frac, rt
		}
		if b.ModelID == "" {
			b.ModelID = best.Name
		}
		if !rt.IsZero() && (data.ResetTime.IsZero() || rt.Before(data.ResetTime)) {
			data.ResetTime = rt
		}
	}
	data.ExtensionBuckets = ExtractExtensionBuckets(data.RawBuckets, data.Models)
	recomputeQuotaStatus(data)
}
