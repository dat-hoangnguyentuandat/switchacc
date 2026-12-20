package automation

import (
	"math"

	"switchacc/internal/engines/codex/telemetry"
)

type QuotaState string

const (
	QuotaEligible  QuotaState = "ELIGIBLE"
	QuotaDepleted  QuotaState = "DEPLETED"
	QuotaUncertain QuotaState = "UNCERTAIN"
)

const depletionThreshold = 0.02

func isValidFraction(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0
}

func EvaluateActiveQuota(data *telemetry.CodexQuotaData) QuotaState {
	if data == nil || !data.HasData || data.IsError {
		return QuotaUncertain
	}
	if data.IsWeeklyOnly {
		if !isValidFraction(data.FractionWeek) {
			return QuotaUncertain
		}
		if data.FractionWeek <= depletionThreshold {
			return QuotaDepleted
		}
		return QuotaEligible
	}
	has5h := isValidFraction(data.Fraction5h)
	hasWeek := isValidFraction(data.FractionWeek)
	if !has5h && !hasWeek {
		return QuotaUncertain
	}
	if (has5h && data.Fraction5h <= depletionThreshold) || (hasWeek && data.FractionWeek <= depletionThreshold) {
		return QuotaDepleted
	}
	return QuotaEligible
}

func EvaluateCandidateQuotaStrict(data *telemetry.CodexQuotaData) QuotaState {
	if data == nil || !data.HasData || data.IsError {
		return QuotaUncertain
	}
	if data.IsWeeklyOnly {
		if !isValidFraction(data.FractionWeek) {
			return QuotaUncertain
		}
		if data.FractionWeek <= depletionThreshold {
			return QuotaDepleted
		}
		return QuotaEligible
	}
	has5h := isValidFraction(data.Fraction5h)
	hasWeek := isValidFraction(data.FractionWeek)
	if !has5h && !hasWeek {
		return QuotaUncertain
	}
	if (has5h && data.Fraction5h <= depletionThreshold) || (hasWeek && data.FractionWeek <= depletionThreshold) {
		return QuotaDepleted
	}
	if !has5h || !hasWeek {
		return QuotaUncertain
	}
	return QuotaEligible
}
