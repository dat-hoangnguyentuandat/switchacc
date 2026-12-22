package automation

import (
	"switchacc/internal/engines/antigravity/telemetry"
	"testing"
)

func TestRefreshDecision(t *testing.T) {
	d := &telemetry.AccountQuotaData{Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Gemini: telemetry.ModelQuotaBucket{ModelID: "gemini", WeeklyKnown: true, WeeklyFraction: .7}}
	check := func(short CycleStatus, switchNow bool) {
		t.Helper()
		got := EvaluateAccountQuotaWithAlias(d, "gemini-pro", "", "")
		if got.FiveHourStatus != short || got.ShouldSwitch != switchNow {
			t.Fatalf("unexpected evaluation %+v", got)
		}
	}
	check(CycleStatusUnknown, false)
	d.Gemini.FiveHourKnown = true
	check(CycleStatusDepleted, true)
	d.QuotaSummaryStale = true
	check(CycleStatusUnknown, false)
	d.QuotaSummaryStale = false
	d.Gemini = telemetry.ModelQuotaBucket{ModelID: "gemini"}
	check(CycleStatusUnknown, false)
}
