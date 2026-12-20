package automation

import "switchacc/internal/engines/codex/telemetry"

type QuotaState string

const (
	QuotaEligible  QuotaState = "ELIGIBLE"
	QuotaDepleted  QuotaState = "DEPLETED"
	QuotaUncertain QuotaState = "UNCERTAIN"
)

const depletionThreshold = 0.05

func EvaluateActiveQuota(data *telemetry.CodexQuotaData) QuotaState {
	if data == nil || !data.HasData || data.IsError {
		return QuotaUncertain
	}
	if data.IsWeeklyOnly {
		if data.FractionWeek <= depletionThreshold {
			return QuotaDepleted
		}
		return QuotaEligible
	}
	if data.Fraction5h <= depletionThreshold || data.FractionWeek <= depletionThreshold {
		return QuotaDepleted
	}
	return QuotaEligible
}

func EvaluateCandidateQuotaStrict(data *telemetry.CodexQuotaData) QuotaState {
	if data == nil || !data.HasData || data.IsError {
		return QuotaUncertain
	}
	if data.IsWeeklyOnly {
		if data.FractionWeek <= depletionThreshold {
			return QuotaDepleted
		}
		return QuotaEligible
	}
	if data.Fraction5h <= depletionThreshold || data.FractionWeek <= depletionThreshold {
		return QuotaDepleted
	}
	return QuotaEligible
}
