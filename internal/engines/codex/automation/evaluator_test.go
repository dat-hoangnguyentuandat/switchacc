package automation

import (
	"math"
	"testing"

	"switchacc/internal/engines/codex/telemetry"
)

func TestEvaluator_DepletionThresholdAndSentinels(t *testing.T) {
	// 0.03 is above 0.02 threshold => eligible (previously 0.05 would have marked depleted)
	above := &telemetry.CodexQuotaData{
		HasData:      true,
		Fraction5h:   0.03,
		FractionWeek: 0.50,
	}
	if got := EvaluateActiveQuota(above); got != QuotaEligible {
		t.Fatalf("EvaluateActiveQuota(0.03) = %v, want ELIGIBLE", got)
	}
	if got := EvaluateCandidateQuotaStrict(above); got != QuotaEligible {
		t.Fatalf("EvaluateCandidateQuotaStrict(0.03) = %v, want ELIGIBLE", got)
	}

	// 0.02 is at threshold => depleted
	atThreshold := &telemetry.CodexQuotaData{
		HasData:      true,
		Fraction5h:   0.02,
		FractionWeek: 0.50,
	}
	if got := EvaluateActiveQuota(atThreshold); got != QuotaDepleted {
		t.Fatalf("EvaluateActiveQuota(0.02) = %v, want DEPLETED", got)
	}
	if got := EvaluateCandidateQuotaStrict(atThreshold); got != QuotaDepleted {
		t.Fatalf("EvaluateCandidateQuotaStrict(0.02) = %v, want DEPLETED", got)
	}

	// Missing 5h window (-1.0) on non-weekly-only must NOT be treated as depleted
	missing5h := &telemetry.CodexQuotaData{
		HasData:      true,
		Fraction5h:   -1.0,
		FractionWeek: 0.80,
	}
	if got := EvaluateActiveQuota(missing5h); got != QuotaEligible {
		t.Fatalf("EvaluateActiveQuota(missing 5h) = %v, want ELIGIBLE", got)
	}
	if got := EvaluateCandidateQuotaStrict(missing5h); got != QuotaUncertain {
		t.Fatalf("EvaluateCandidateQuotaStrict(missing 5h) = %v, want UNCERTAIN", got)
	}

	// NaN / Inf / -1.0 in both windows => UNCERTAIN (never DEPLETED)
	for name, d := range map[string]*telemetry.CodexQuotaData{
		"both_missing": {HasData: true, Fraction5h: -1.0, FractionWeek: -1.0},
		"nan_inf":      {HasData: true, Fraction5h: math.NaN(), FractionWeek: math.Inf(-1)},
		"weekly_nan":   {HasData: true, IsWeeklyOnly: true, Fraction5h: -1.0, FractionWeek: math.NaN()},
		"weekly_neg":   {HasData: true, IsWeeklyOnly: true, Fraction5h: -1.0, FractionWeek: -1.0},
	} {
		if got := EvaluateActiveQuota(d); got != QuotaUncertain {
			t.Fatalf("EvaluateActiveQuota(%s) = %v, want UNCERTAIN", name, got)
		}
		if got := EvaluateCandidateQuotaStrict(d); got != QuotaUncertain {
			t.Fatalf("EvaluateCandidateQuotaStrict(%s) = %v, want UNCERTAIN", name, got)
		}
	}

	// Weekly-only healthy with Fraction5h = -1.0 => ELIGIBLE
	weeklyHealthy := &telemetry.CodexQuotaData{
		HasData:      true,
		IsWeeklyOnly: true,
		Fraction5h:   -1.0,
		FractionWeek: 0.03,
	}
	if got := EvaluateActiveQuota(weeklyHealthy); got != QuotaEligible {
		t.Fatalf("EvaluateActiveQuota(weeklyHealthy) = %v, want ELIGIBLE", got)
	}
	if got := EvaluateCandidateQuotaStrict(weeklyHealthy); got != QuotaEligible {
		t.Fatalf("EvaluateCandidateQuotaStrict(weeklyHealthy) = %v, want ELIGIBLE", got)
	}
}
