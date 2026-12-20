package automation

import (
	"strconv"
	"strings"
	"unicode"

	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/telemetry"
)

func tokenizeModelField(raw string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.TrimSpace(raw)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func hasWordBoundaryContains(haystack, needle string) bool {
	h := strings.ToLower(strings.TrimSpace(haystack))
	n := strings.ToLower(strings.TrimSpace(needle))
	if h == "" || n == "" {
		return false
	}
	if h == n {
		return true
	}
	hToks := tokenizeModelField(h)
	nToks := tokenizeModelField(n)
	if len(nToks) == 0 || len(nToks) > len(hToks) {
		return false
	}
	for i := 0; i <= len(hToks)-len(nToks); i++ {
		match := true
		for j := range nToks {
			if hToks[i+j] != nToks[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func stripThinkingLevelSuffix(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, suf := range []string{"-thinking", "_thinking", " (thinking)", "-high", "-medium", "-low", "-fast"} {
		if strings.HasSuffix(lower, suf) {
			return strings.TrimSpace(s[:len(s)-len(suf)])
		}
	}
	return strings.TrimSpace(s)
}

func stripDisabledModelSuffix(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, suf := range []string{"-disabled", "_disabled", " (disabled)"} {
		if strings.HasSuffix(lower, suf) {
			return strings.TrimSpace(s[:len(s)-len(suf)])
		}
	}
	return strings.TrimSpace(s)
}

func parseModelMajorVersion(raw string) (int, bool) {
	for _, tok := range tokenizeModelField(raw) {
		if len(tok) > 0 && tok[0] >= '0' && tok[0] <= '9' {
			if v, err := strconv.Atoi(tok); err == nil {
				return v, true
			}
		}
	}
	return 0, false
}

func isRestrictedModelTier(tier string) bool {
	t := telemetry.NormalizeTier(tier)
	return t == telemetry.TierFree
}

func hasConcreteModelCatalogItems(quota *telemetry.AccountQuotaData) bool {
	if quota == nil {
		return false
	}
	for _, m := range quota.Models {
		if strings.TrimSpace(m.Name) != "" && !m.QuotaInfoMissing {
			return true
		}
	}
	return false
}

func matchesModelItem(item telemetry.ModelQuotaItem, modelID, alias, label string) bool {
	candidates := []string{
		stripDisabledModelSuffix(stripThinkingLevelSuffix(modelID)),
		stripDisabledModelSuffix(stripThinkingLevelSuffix(alias)),
		stripDisabledModelSuffix(stripThinkingLevelSuffix(label)),
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(item.Name), c) ||
			strings.EqualFold(strings.TrimSpace(item.DisplayName), c) ||
			hasWordBoundaryContains(item.Name, c) ||
			hasWordBoundaryContains(item.DisplayName, c) {
			return true
		}
	}
	return false
}

func isMatchedModelItemFamilyEligible(item telemetry.ModelQuotaItem, modelID, alias, label string) bool {
	wantPool := model.ResolveQuotaPool(modelID, alias, label, "")
	gotPool := model.ResolveQuotaPool(item.Name, "", item.DisplayName, "")
	return wantPool == model.QuotaPoolUnknown || gotPool == model.QuotaPoolUnknown || wantPool == gotPool
}

func isExtensionBucketEligible(quota *telemetry.AccountQuotaData, modelID, alias, label string) bool {
	if quota == nil || len(quota.ExtensionBuckets) == 0 {
		return false
	}
	for k, b := range quota.ExtensionBuckets {
		if hasWordBoundaryContains(k, modelID) || hasWordBoundaryContains(k, alias) || hasWordBoundaryContains(b.ModelID, modelID) {
			return !b.Disabled
		}
	}
	return false
}

func matchesExtensionRawBucket(b telemetry.ModelQuotaBucket, modelID, alias, label string) bool {
	return hasWordBoundaryContains(b.ModelID, modelID) ||
		hasWordBoundaryContains(b.ModelID, alias) ||
		hasWordBoundaryContains(b.ModelID, label)
}

// EvaluateModelEntitlement checks whether quota indicates the account is entitled to use modelID.
func EvaluateModelEntitlement(quota *telemetry.AccountQuotaData, modelID, alias, label string) EntitlementStatus {
	if quota == nil {
		return EntitlementUnknown
	}
	if quota.TosBlocked || quota.IsForbidden {
		return EntitlementUnsupported
	}
	if hasConcreteModelCatalogItems(quota) {
		for _, item := range quota.Models {
			if matchesModelItem(item, modelID, alias, label) && isMatchedModelItemFamilyEligible(item, modelID, alias, label) {
				return EntitlementSupported
			}
		}
	}
	if isExtensionBucketEligible(quota, modelID, alias, label) {
		return EntitlementSupported
	}
	pool := model.ResolveQuotaPool(modelID, alias, label, "")
	if pool == model.QuotaPoolClaude && quota.Claude.Disabled {
		return EntitlementUnsupported
	}
	if pool == model.QuotaPoolGemini && quota.Gemini.Disabled {
		return EntitlementUnsupported
	}
	if isRestrictedModelTier(quota.Tier) && strings.Contains(strings.ToLower(modelID+" "+alias+" "+label), "ultra") {
		return EntitlementUnsupported
	}
	return EntitlementSupported
}

// IsModelSupportedByAccount reports whether quota allows running modelID.
func IsModelSupportedByAccount(quota *telemetry.AccountQuotaData, modelID, alias, label string) bool {
	return EvaluateModelEntitlement(quota, modelID, alias, label) != EntitlementUnsupported
}
