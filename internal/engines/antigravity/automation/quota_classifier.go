package automation

import (
	"strings"
	"time"

	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/telemetry"
)

const (
	lowQuotaThreshold      = 0.20
	depletedQuotaThreshold = 0.02
)

var dynamicExtensionStopwords = map[string]struct{}{
	"model": {}, "models": {}, "gemini": {}, "claude": {}, "preview": {}, "latest": {}, "default": {},
}

// ClassifyQuotaState maps a remaining fraction and disabled flag to a QuotaState.
func ClassifyQuotaState(fraction float64, disabled bool) QuotaState {
	if disabled {
		return QuotaStateDisabled
	}
	switch {
	case fraction <= depletedQuotaThreshold:
		return QuotaStateDepleted
	case fraction < lowQuotaThreshold:
		return QuotaStateLow
	case fraction >= 0.99:
		return QuotaStatePristine
	default:
		return QuotaStateHealthy
	}
}

func fractionToCycleStatus(fraction float64, disabled bool, known bool) CycleStatus {
	if disabled {
		return CycleStatusDisabled
	}
	if !known || fraction < 0 {
		return CycleStatusUnknown
	}
	switch {
	case fraction <= depletedQuotaThreshold:
		return CycleStatusDepleted
	case fraction < lowQuotaThreshold:
		return CycleStatusLow
	default:
		return CycleStatusHealthy
	}
}

// ResolveActiveModelCategoryWithAlias classifies a model into claude, gemini, extension, or unknown.
func ResolveActiveModelCategoryWithAlias(modelID, alias, label string) QuotaCategory {
	pool := model.ResolveQuotaPool(modelID, alias, label, "")
	switch pool {
	case model.QuotaPoolClaude:
		return QuotaCategoryClaude
	case model.QuotaPoolGemini:
		return QuotaCategoryGemini
	default:
		if strings.TrimSpace(modelID) != "" || strings.TrimSpace(alias) != "" || strings.TrimSpace(label) != "" {
			return QuotaCategoryExtension
		}
		return QuotaCategoryUnknown
	}
}

func extractDynamicGeminiExtensionToken(modelID, alias, label string) string {
	for _, field := range []string{modelID, alias, label} {
		for _, tok := range tokenizeModelField(field) {
			if _, stop := dynamicExtensionStopwords[tok]; stop {
				continue
			}
			if len(tok) >= 3 {
				return tok
			}
		}
	}
	return ""
}

func resolveDynamicExtensionToken(quota *telemetry.AccountQuotaData, modelID, alias, label string) string {
	if quota == nil || len(quota.ExtensionBuckets) == 0 {
		return ""
	}
	for k := range quota.ExtensionBuckets {
		if hasWordBoundaryContains(k, modelID) || hasWordBoundaryContains(k, alias) || hasWordBoundaryContains(k, label) {
			return k
		}
	}
	return extractDynamicGeminiExtensionToken(modelID, alias, label)
}

func collectRawFamilyDisabledFlags(quota *telemetry.AccountQuotaData, pool string) (fiveHourDisabled, weeklyDisabled bool) {
	if quota == nil {
		return false, false
	}
	for _, b := range quota.RawBuckets {
		if model.ResolveQuotaPool(b.ModelID, "", "", b.TokenType) != pool {
			continue
		}
		if (b.Disabled && !b.WeeklyDisabled) || b.FiveHourDisabled {
			fiveHourDisabled = true
		}
		if b.WeeklyDisabled {
			weeklyDisabled = true
		}
	}
	return fiveHourDisabled, weeklyDisabled
}

func findExactActiveModelQuotaItem(quota *telemetry.AccountQuotaData, modelID, alias, label string) (telemetry.ModelQuotaItem, bool) {
	if quota == nil {
		return telemetry.ModelQuotaItem{}, false
	}
	for _, item := range quota.Models {
		if telemetry.IsSummaryBucketName(item.Name) {
			continue
		}
		if matchesModelItem(item, modelID, alias, label) {
			return item, true
		}
	}
	return telemetry.ModelQuotaItem{}, false
}

func effectiveExtensionWeeklyFraction(b telemetry.ModelQuotaBucket) float64 {
	if b.HasWeekly() {
		return b.WeeklyFraction
	}
	return b.RemainingFraction
}

func evaluateExtensionBuckets(quota *telemetry.AccountQuotaData, modelID, alias, label string) (telemetry.ModelQuotaBucket, bool) {
	if quota == nil {
		return telemetry.ModelQuotaBucket{}, false
	}
	tok := resolveDynamicExtensionToken(quota, modelID, alias, label)
	if tok != "" {
		if b, ok := quota.ExtensionBuckets[tok]; ok {
			return b, true
		}
	}
	for _, b := range quota.RawBuckets {
		if matchesExtensionRawBucket(b, modelID, alias, label) {
			return b, true
		}
	}
	return telemetry.ModelQuotaBucket{}, false
}

// EvaluateAccountQuotaWithAlias evaluates an account's quota state and switch eligibility for modelID.
func EvaluateAccountQuotaWithAlias(quota *telemetry.AccountQuotaData, modelID, alias, label string) ModelQuotaEvaluation {
	eval := ModelQuotaEvaluation{
		ModelID:    strings.TrimSpace(modelID),
		ModelLabel: strings.TrimSpace(label),
		Category:   ResolveActiveModelCategoryWithAlias(modelID, alias, label),
	}
	if quota == nil {
		eval.State = QuotaStateUnknown
		eval.Entitlement = EntitlementUnknown
		eval.IsEligible = false
		eval.ReasonCode = "missing_quota"
		eval.Reason = "quota data unavailable"
		return eval
	}

	eval.AccountEmail = quota.Email
	if quota.QuotaSummaryStale || quota.Status == telemetry.QuotaStatusError || quota.Status == telemetry.QuotaStatusDisabled {
		eval.State = QuotaStateUnknown
		eval.FiveHourStatus, eval.WeeklyStatus = CycleStatusUnknown, CycleStatusUnknown
		eval.ReasonCode = "no_fresh_telemetry"
		return eval
	}
	eval.Entitlement = EvaluateModelEntitlement(quota, modelID, alias, label)
	if eval.Entitlement == EntitlementUnknown {
		eval.State = QuotaStateUnknown
		eval.FiveHourStatus, eval.WeeklyStatus = CycleStatusUnknown, CycleStatusUnknown
		eval.ReasonCode = "entitlement_unknown"
		return eval
	}
	if eval.Entitlement == EntitlementUnsupported {
		eval.State = QuotaStateDisabled
		eval.ShouldSwitch = true
		eval.IsEligible = false
		eval.ReasonCode = "model_unsupported"
		eval.Reason = "account not entitled to model"
		return eval
	}

	var bucket telemetry.ModelQuotaBucket
	var hasBucket bool
	fromModelItem := false
	switch eval.Category {
	case QuotaCategoryClaude:
		bucket = quota.Claude
		hasBucket = bucket.ModelID != "" || !bucket.ResetTime.IsZero() || bucket.RemainingFraction > 0
		fhDis, wkDis := collectRawFamilyDisabledFlags(quota, model.QuotaPoolClaude)
		bucket.FiveHourDisabled = bucket.FiveHourDisabled || fhDis
		bucket.WeeklyDisabled = bucket.WeeklyDisabled || wkDis
	case QuotaCategoryGemini:
		bucket = quota.Gemini
		hasBucket = bucket.ModelID != "" || !bucket.ResetTime.IsZero() || bucket.RemainingFraction > 0
		fhDis, wkDis := collectRawFamilyDisabledFlags(quota, model.QuotaPoolGemini)
		bucket.FiveHourDisabled = bucket.FiveHourDisabled || fhDis
		bucket.WeeklyDisabled = bucket.WeeklyDisabled || wkDis
	default:
		bucket, hasBucket = evaluateExtensionBuckets(quota, modelID, alias, label)
	}

	if item, ok := findExactActiveModelQuotaItem(quota, modelID, alias, label); ok && !hasBucket && !item.QuotaInfoMissing {
		frac := item.EffectiveFraction()
		fromModelItem = true
		bucket = telemetry.ModelQuotaBucket{
			ModelID:           item.Name,
			RemainingFraction: frac,
			WeeklyKnown:       true,
			WeeklyFraction:    frac,
		}
		if item.ResetTime != "" {
			bucket.ResetTime, _ = time.Parse(time.RFC3339Nano, item.ResetTime)
		}
		hasBucket = true
	}

	if !hasBucket {
		eval.State = QuotaStateUnknown
		eval.FiveHourStatus = CycleStatusUnknown
		eval.WeeklyStatus = CycleStatusUnknown
		eval.IsEligible = false
		eval.ReasonCode = "no_matching_bucket"
		return eval
	}

	fhFrac := bucket.FiveHourFraction
	knownShort := bucket.HasFiveHour()
	knownWeekly := bucket.HasWeekly()
	if eval.Category == QuotaCategoryExtension && !knownWeekly {
		knownWeekly = true
	}
	if telemetry.NormalizeTier(quota.Tier) == telemetry.TierFree || eval.Category == QuotaCategoryExtension {
		knownShort = false
	}
	wkFrac := effectiveExtensionWeeklyFraction(bucket)

	eval.FiveHourFraction = fhFrac
	eval.FiveHourDisabled = knownShort && (bucket.FiveHourDisabled || bucket.Disabled)
	eval.FiveHourReset = bucket.FiveHourReset
	eval.WeeklyFraction = wkFrac
	eval.WeeklyDisabled = bucket.WeeklyDisabled || bucket.Disabled
	eval.WeeklyReset = bucket.WeeklyReset
	eval.CanonicalReset = bucket.ResetTime

	eval.FiveHourStatus = fractionToCycleStatus(fhFrac, eval.FiveHourDisabled, knownShort)
	eval.WeeklyStatus = fractionToCycleStatus(wkFrac, eval.WeeklyDisabled, knownWeekly)
	if telemetry.NormalizeTier(quota.Tier) == telemetry.TierFree || eval.Category == QuotaCategoryExtension || fromModelItem {
		eval.FiveHourStatus = CycleStatusNotApplicable
	}

	state, shouldSwitch, eligible, reasonCode := EvaluateCycleTruthTable(eval.FiveHourStatus, eval.WeeklyStatus)
	eval.State = state
	eval.ShouldSwitch = shouldSwitch
	eval.IsEligible = eligible
	eval.ReasonCode = reasonCode
	if !eval.ShouldSwitch && telemetry.NormalizeTier(quota.Tier) != telemetry.TierFree {
		if item, ok := findExactActiveModelQuotaItem(quota, modelID, alias, label); ok && !item.QuotaInfoMissing &&
			(item.RemainingFraction != nil || item.Percentage > 0 || item.IsQuotaExhausted || item.Proto3ZeroInferred) && item.EffectiveFraction() <= depletedQuotaThreshold {
			eval.State, eval.ShouldSwitch, eval.IsEligible, eval.ReasonCode = QuotaStateDepleted, true, false, "model_item_depleted"
		}
	}
	return eval
}
