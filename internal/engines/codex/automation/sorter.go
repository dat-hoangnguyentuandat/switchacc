package automation

import (
	"sort"
	"strings"

	"switchacc/internal/engines/codex/telemetry"
)

type CandidateAccount struct {
	Email         string  `json:"email"`
	Fraction5h    float64 `json:"fraction_5h"`
	FractionWeek  float64 `json:"fraction_week"`
	OriginalIndex int     `json:"original_index"`
	Status        string  `json:"status"`
	TokenValid    bool    `json:"token_valid"`
	PlanType      string  `json:"plan_type"`
	IsWeeklyOnly  bool    `json:"is_weekly_only"`
	IsError       bool    `json:"is_error"`
}

type CandidateExclusion struct {
	Email     string `json:"email"`
	Criterion int    `json:"criterion"`
	Reason    string `json:"reason"`
}

func FilterEligibleCandidates(candidates []CandidateAccount, activeEmail string) ([]CandidateAccount, []CandidateExclusion) {
	normActive := strings.ToLower(strings.TrimSpace(activeEmail))
	eligible := make([]CandidateAccount, 0, len(candidates))
	var exclusions []CandidateExclusion

	for _, c := range candidates {
		email := strings.ToLower(strings.TrimSpace(c.Email))
		if email == "" {
			continue
		}
		if normActive != "" && strings.EqualFold(email, normActive) {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 1, Reason: "already active"})
			continue
		}
		if strings.EqualFold(c.Status, "off") {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 2, Reason: "disabled"})
			continue
		}
		if !c.TokenValid {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 3, Reason: "invalid token"})
			continue
		}
		if c.IsError {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 4, Reason: "quota error"})
			continue
		}
		q := &telemetry.CodexQuotaData{
			Fraction5h:   c.Fraction5h,
			FractionWeek: c.FractionWeek,
			IsWeeklyOnly: c.IsWeeklyOnly,
			HasData:      true,
			IsError:      c.IsError,
		}
		if EvaluateCandidateQuotaStrict(q) != QuotaEligible {
			exclusions = append(exclusions, CandidateExclusion{Email: email, Criterion: 5, Reason: "depleted"})
			continue
		}
		eligible = append(eligible, c)
	}
	return eligible, exclusions
}

func SortCandidates(candidates []CandidateAccount) []CandidateAccount {
	out := make([]CandidateAccount, len(candidates))
	copy(out, candidates)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FractionWeek != out[j].FractionWeek {
			return out[i].FractionWeek > out[j].FractionWeek
		}
		if out[i].Fraction5h != out[j].Fraction5h {
			return out[i].Fraction5h > out[j].Fraction5h
		}
		return out[i].OriginalIndex < out[j].OriginalIndex
	})
	return out
}
