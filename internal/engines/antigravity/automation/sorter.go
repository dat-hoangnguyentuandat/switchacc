package automation

import (
	"sort"
	"strings"

	"switchacc/internal/engines/antigravity/store"
	"switchacc/internal/engines/antigravity/telemetry"
)

func tierPreferenceGroup(tier string) int {
	switch telemetry.NormalizeTier(tier) {
	case telemetry.TierUltra:
		return 0
	case telemetry.TierPro:
		return 1
	case telemetry.TierBiz:
		return 2
	case telemetry.TierFree:
		return 3
	default:
		return 4
	}
}

// BuildCandidateAccount constructs a CandidateAccount with its quota evaluation for modelID.
func BuildCandidateAccount(email string, index int, status string, tokenValid bool, refreshToken string, quota *telemetry.AccountQuotaData, modelID, alias, label string) CandidateAccount {
	eval := EvaluateAccountQuotaWithAlias(quota, modelID, alias, label)
	tier := ""
	hasFresh := false
	if quota != nil {
		tier = telemetry.NormalizeTier(quota.Tier)
		hasFresh = !quota.LastUpdated.IsZero()
	}
	return CandidateAccount{
		Email:        strings.ToLower(strings.TrimSpace(email)),
		Index:        index,
		Status:       status,
		TokenValid:   tokenValid,
		RefreshToken: refreshToken,
		HasFreshPoll: hasFresh,
		Evaluation:   eval,
		RawQuota:     quota,
		Tier:         tier,
	}
}

// FilterEligibleCandidatesWithTokens filters candidates for switching away from activeEmail, returning eligible accounts and exclusion reasons.
func FilterEligibleCandidatesWithTokens(candidates []CandidateAccount, activeEmail string, coActiveModels []string) ([]CandidateAccount, []CandidateExclusion) {
	activeNorm := strings.ToLower(strings.TrimSpace(activeEmail))
	eligible := make([]CandidateAccount, 0, len(candidates))
	exclusions := make([]CandidateExclusion, 0)

	for _, cand := range candidates {
		email := strings.ToLower(strings.TrimSpace(cand.Email))
		if email == "" || email == activeNorm {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(cand.Status), store.AccountStatusOff) {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 1, Reason: "status_off"})
			continue
		}
		if !cand.TokenValid {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 2, Reason: "token_invalid"})
			continue
		}
		if cand.RawQuota != nil && (cand.RawQuota.TosBlocked || cand.RawQuota.IsForbidden) {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 3, Reason: "tos_or_forbidden"})
			continue
		}
		if !cand.Evaluation.IsEligible || cand.Evaluation.ShouldSwitch {
			reason := cand.Evaluation.ReasonCode
			if reason == "" {
				reason = "quota_ineligible"
			}
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 4, Reason: reason})
			continue
		}
		coBlocked := false
		for _, coModel := range coActiveModels {
			if strings.TrimSpace(coModel) == "" {
				continue
			}
			coEval := EvaluateAccountQuotaWithAlias(cand.RawQuota, coModel, "", "")
			if !coEval.IsEligible {
				coBlocked = true
				exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 5, Reason: "co_active_model_ineligible"})
				break
			}
		}
		if coBlocked {
			continue
		}
		eligible = append(eligible, cand)
	}
	return eligible, exclusions
}

// SortCandidatesBurnDownWithTier sorts eligible candidates by tier preference, higher remaining quota, and earlier reset time.
func SortCandidatesBurnDownWithTier(candidates []CandidateAccount) {
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		ta, tb := tierPreferenceGroup(a.Tier), tierPreferenceGroup(b.Tier)
		if ta != tb {
			return ta < tb
		}
		if a.Evaluation.FiveHourFraction != b.Evaluation.FiveHourFraction {
			return a.Evaluation.FiveHourFraction > b.Evaluation.FiveHourFraction
		}
		if a.Evaluation.WeeklyFraction != b.Evaluation.WeeklyFraction {
			return a.Evaluation.WeeklyFraction > b.Evaluation.WeeklyFraction
		}
		return a.Email < b.Email
	})
}
