package telemetry

import "strings"

const (
	TierFree    = "FREE"
	TierPro     = "PRO"
	TierUltra   = "ULTRA"
	TierBiz     = "BIZ"
	TierUnknown = "UNKNOWN"
)

// NormalizeTier maps raw Cloud Code tier IDs or names to canonical tier labels (FREE, PRO, ULTRA, BIZ).
func NormalizeTier(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	switch {
	case strings.Contains(s, "ULTRA") || strings.Contains(s, "ULTIMATE") || strings.Contains(s, "G1-ULTRA") || strings.Contains(s, "AI-ULTRA"):
		return TierUltra
	case strings.Contains(s, "ENTERPRISE") || strings.Contains(s, "STANDARD") || strings.Contains(s, "TEAM") || strings.Contains(s, "BUSINESS") || strings.Contains(s, "BIZ") || strings.Contains(s, "WORKSPACE"):
		return TierBiz
	case strings.Contains(s, "PRO") || strings.Contains(s, "G1-PRO") || strings.Contains(s, "PAID"):
		return TierPro
	case strings.Contains(s, "FREE") || strings.Contains(s, "LEGACY") || strings.Contains(s, "INDIVIDUAL"):
		return TierFree
	default:
		return "--"
	}
}
