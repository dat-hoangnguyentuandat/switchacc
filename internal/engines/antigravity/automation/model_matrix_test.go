package automation

import (
	"context"
	"reflect"
	"switchacc/internal/engines/antigravity/manager"
	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/engines/antigravity/telemetry"
	"testing"
)

func modelMatrixQuota() *telemetry.AccountQuotaData {
	return &telemetry.AccountQuotaData{Tier: "PRO", Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Gemini: telemetry.ModelQuotaBucket{ModelID: "gemini", FiveHourKnown: true, FiveHourFraction: .8, WeeklyKnown: true, WeeklyFraction: .8}}
}
func TestModelEntitlementMatrix(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*telemetry.AccountQuotaData)
		want EntitlementStatus
	}{
		{"catalog", func(q *telemetry.AccountQuotaData) {}, EntitlementSupported},
		{"missing-model", func(q *telemetry.AccountQuotaData) { q.Models = []telemetry.ModelQuotaItem{{Name: "claude-sonnet"}} }, EntitlementUnsupported},
		{"locked", func(q *telemetry.AccountQuotaData) {
			q.Models = []telemetry.ModelQuotaItem{{Name: "gemini-pro-disabled"}}
		}, EntitlementUnsupported},
		{"disabled-with-reset", func(q *telemetry.AccountQuotaData) {
			q.Models = []telemetry.ModelQuotaItem{{Name: "gemini-pro-disabled", ResetTime: "2030-01-01T00:00:00Z"}}
		}, EntitlementSupported},
		{"family-locked", func(q *telemetry.AccountQuotaData) { q.Gemini.Disabled = true }, EntitlementUnsupported},
		{"summary-only", func(q *telemetry.AccountQuotaData) {
			q.Models = []telemetry.ModelQuotaItem{{Name: "gemini-weekly"}, {Name: "3p-5h"}}
		}, EntitlementUnsupported},
		{"stale-without-catalog", func(q *telemetry.AccountQuotaData) { q.Models = nil; q.QuotaSummaryStale = true }, EntitlementUnknown},
		{"catalog-without-quota", func(q *telemetry.AccountQuotaData) { q.Gemini = telemetry.ModelQuotaBucket{} }, EntitlementSupported},
		{"no-data", func(q *telemetry.AccountQuotaData) { *q = telemetry.AccountQuotaData{} }, EntitlementUnknown},
		{"http-error", func(q *telemetry.AccountQuotaData) { q.Status = telemetry.QuotaStatusError }, EntitlementUnknown},
		{"unauthorized", func(q *telemetry.AccountQuotaData) { q.Status = telemetry.QuotaStatusUnauthorized }, EntitlementUnsupported},
		{"prefixed-id", func(q *telemetry.AccountQuotaData) {
			q.Models = []telemetry.ModelQuotaItem{{Name: "models/gemini-pro", QuotaInfoMissing: true}}
		}, EntitlementSupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := modelMatrixQuota()
			tc.edit(q)
			got := EvaluateModelEntitlement(q, "gemini-pro", "", "")
			if got != tc.want {
				t.Fatalf("got%s want%s", got, tc.want)
			}
			if IsModelSupportedByAccount(q, "gemini-pro", "", "") != (tc.want == EntitlementSupported) {
				t.Fatal("unknown permission counted as supported")
			}
		})
	}
}
func TestMissingCyclesHoldAndInapplicableCyclesContinue(t *testing.T) {
	for _, tc := range []struct {
		name                string
		edit                func(*telemetry.AccountQuotaData)
		eligible, switchNow bool
		short               CycleStatus
	}{
		{"dual", func(q *telemetry.AccountQuotaData) {}, true, false, CycleStatusHealthy},
		{"missing-five-hour", func(q *telemetry.AccountQuotaData) { q.Gemini.FiveHourKnown = false; q.Gemini.FiveHourFraction = 0 }, false, false, CycleStatusUnknown},
		{"missing-weekly", func(q *telemetry.AccountQuotaData) { q.Gemini.WeeklyKnown = false; q.Gemini.WeeklyFraction = 0 }, false, false, CycleStatusHealthy},
		{"no-quota", func(q *telemetry.AccountQuotaData) { q.Gemini = telemetry.ModelQuotaBucket{} }, false, false, CycleStatusUnknown},
		{"free-weekly", func(q *telemetry.AccountQuotaData) {
			q.Tier = "FREE"
			q.Gemini.FiveHourKnown = false
			q.Gemini.FiveHourFraction = 0
		}, true, false, CycleStatusNotApplicable},
		{"free-weekly-exhausted", func(q *telemetry.AccountQuotaData) { q.Tier = "FREE"; q.Gemini.WeeklyFraction = 0 }, false, true, CycleStatusNotApplicable},
		{"stale", func(q *telemetry.AccountQuotaData) { q.QuotaSummaryStale = true }, false, false, CycleStatusUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := modelMatrixQuota()
			tc.edit(q)
			e := EvaluateAccountQuotaWithAlias(q, "gemini-pro", "", "")
			if e.IsEligible != tc.eligible || e.ShouldSwitch != tc.switchNow || e.FiveHourStatus != tc.short {
				t.Fatalf("%+v", e)
			}
		})
	}
	q := &telemetry.AccountQuotaData{Tier: "PRO", ExtensionBuckets: map[string]telemetry.ModelQuotaBucket{"custom": {ModelID: "custom", RemainingFraction: .4}}}
	e := EvaluateAccountQuotaWithAlias(q, "custom", "", "")
	if !e.IsEligible || e.FiveHourStatus != CycleStatusNotApplicable || e.WeeklyFraction != .4 {
		t.Fatalf("extension %+v", e)
	}
}
func TestAllCyclePairs(t *testing.T) {
	states := []CycleStatus{CycleStatusHealthy, CycleStatusLow, CycleStatusDepleted, CycleStatusDisabled, CycleStatusUnknown, CycleStatusNotApplicable}
	for _, a := range states {
		for _, b := range states {
			_, sw, eligible, _ := EvaluateCycleTruthTable(a, b)
			expectedSwitch := a == CycleStatusDepleted || b == CycleStatusDepleted || a == CycleStatusDisabled || b == CycleStatusDisabled
			expectedEligible := !expectedSwitch && a != CycleStatusUnknown && b != CycleStatusUnknown && (a == CycleStatusHealthy || b == CycleStatusHealthy || a == CycleStatusLow || b == CycleStatusLow)
			if sw != expectedSwitch || eligible != expectedEligible {
				t.Fatalf("%s/%s switch%v eligible%v", a, b, sw, eligible)
			}
		}
	}
}
func TestReactiveSwitchChecksNewCoactiveModel(t *testing.T) {
	c := policyController(t)
	c.activeThreadsFn = func(context.Context) ([]reloader.ActiveThread, error) {
		return []reloader.ActiveThread{{Model: "claude-sonnet"}, {Model: "CLAUDE-SONNET"}, {Model: "gemini-pro"}}, nil
	}
	b, _ := c.cache.Get("b")
	b.Claude = telemetry.ModelQuotaBucket{ModelID: "claude", WeeklyKnown: true, WeeklyFraction: 0}
	c.cache.Update(b)
	var calls []string
	c.switchFn = func(_ context.Context, email string, _ manager.SwitchOptions) (*manager.SwitchResult, error) {
		calls = append(calls, email)
		return &manager.SwitchResult{Success: true}, nil
	}
	if err := c.triggerSwitch(context.Background(), &SwitchDecision{ShouldSwitch: true, TriggerModelID: "gemini-pro"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"c"}) {
		t.Fatalf("coactive depleted account selected %v", calls)
	}
}
func TestCatalogOnlyModelDoesNotImplyZeroQuota(t *testing.T) {
	q := modelMatrixQuota()
	q.Gemini = telemetry.ModelQuotaBucket{}
	e := EvaluateAccountQuotaWithAlias(q, "gemini-pro", "", "")
	if e.ShouldSwitch || e.IsEligible {
		t.Fatalf("catalog-only data fabricated quota %+v", e)
	}
}

func TestModelAliasAndExtensionQuota(t *testing.T) {
	q := modelMatrixQuota()
	if got := EvaluateModelEntitlement(q, "MODEL_PLACEHOLDER_TEST", "gemini-pro-high", "Gemini Pro"); got != EntitlementSupported {
		t.Fatalf("alias %s", got)
	}
	fraction := .5
	q = &telemetry.AccountQuotaData{Tier: "PRO", Models: []telemetry.ModelQuotaItem{{Name: "custom-orion", DisplayName: "Orion", RemainingFraction: &fraction}}}
	e := EvaluateAccountQuotaWithAlias(q, "custom-orion", "", "Orion")
	if !e.IsEligible || e.ShouldSwitch || e.FiveHourStatus != CycleStatusNotApplicable || e.WeeklyFraction != fraction {
		t.Fatalf("extension catalog %+v", e)
	}
	q.Models[0].RemainingFraction = nil
	q.Models[0].QuotaInfoMissing = true
	e = EvaluateAccountQuotaWithAlias(q, "custom-orion", "", "Orion")
	if e.ShouldSwitch || e.IsEligible {
		t.Fatalf("missing extension quota %+v", e)
	}
}
