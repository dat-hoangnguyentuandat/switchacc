package automation

import (
	"math"
	"sort"
	"strings"

	"switchacc/internal/engines/antigravity/store"
	"switchacc/internal/engines/antigravity/telemetry"
)

func tierRank(tier string) int {
	switch telemetry.NormalizeTier(tier) {
	case telemetry.TierFree:
		return 1
	case telemetry.TierBiz:
		return 2
	case telemetry.TierPro:
		return 3
	case telemetry.TierUltra:
		return 4
	default:
		return 0
	}
}
func tierPreferenceGroup(tier, activeTier string) int {
	rank, active := tierRank(tier), tierRank(activeTier)
	if active == 0 || rank == active {
		return 0
	}
	if rank > active {
		return rank - active
	}
	if rank > 0 {
		return 10 + active - rank
	}
	return 99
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
		if cand.RawQuota != nil && (isPermanentAuthError(cand.RawQuota)) {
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
			if !coEval.IsEligible || coEval.ShouldSwitch {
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

// SortCandidatesBurnDownWithTier preserves the active tier, uses weekly quota
// in ascending order, then applicable 5h quota in descending order and store order.
func SortCandidatesBurnDownWithTier(candidates []CandidateAccount, activeTier ...string) {
	active := ""
	if len(activeTier) > 0 {
		active = activeTier[0]
	}
	weekly := func(e ModelQuotaEvaluation) float64 {
		if e.WeeklyDisabled || e.WeeklyStatus == CycleStatusUnknown || e.WeeklyStatus == CycleStatusDisabled || e.WeeklyStatus == CycleStatusNotApplicable {
			return -1
		}
		if e.WeeklyStatus == "" && e.WeeklyFraction == 0 {
			return -1
		}
		return e.WeeklyFraction
	}
	shortApplicable := func(e ModelQuotaEvaluation) bool {
		return !e.FiveHourDisabled && (e.FiveHourStatus == CycleStatusHealthy || e.FiveHourStatus == CycleStatusLow || e.FiveHourStatus == CycleStatusDepleted)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		ga, gb := tierPreferenceGroup(a.Tier, active), tierPreferenceGroup(b.Tier, active)
		if ga != gb {
			return ga < gb
		}
		wa, wb := weekly(a.Evaluation), weekly(b.Evaluation)
		if (wa >= 0) != (wb >= 0) {
			return wa >= 0
		}
		if wa >= 0 && math.Abs(wa-wb) > 0.0001 {
			return wa < wb
		}
		sa, sb := shortApplicable(a.Evaluation), shortApplicable(b.Evaluation)
		if sa != sb {
			return sa
		}
		if sa && math.Abs(a.Evaluation.FiveHourFraction-b.Evaluation.FiveHourFraction) > 0.0001 {
			return a.Evaluation.FiveHourFraction > b.Evaluation.FiveHourFraction
		}
		return a.Index < b.Index
	})
}
