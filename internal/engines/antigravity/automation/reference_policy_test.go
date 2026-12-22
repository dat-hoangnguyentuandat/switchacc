package automation

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/manager"
	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/engines/antigravity/telemetry"
	"testing"
	"time"
)

func TestReferenceTierGroups(t *testing.T) {
	for _, tc := range []struct {
		active, tier string
		want         int
	}{
		{"PRO", "PRO", 0}, {"PRO", "ULTRA", 1}, {"PRO", "BIZ", 11}, {"PRO", "FREE", 12}, {"PRO", "", 99},
		{"BIZ", "BIZ", 0}, {"BIZ", "PRO", 1}, {"BIZ", "ULTRA", 2}, {"BIZ", "FREE", 11},
		{"FREE", "BIZ", 1}, {"FREE", "PRO", 2}, {"FREE", "ULTRA", 3}, {"", "ULTRA", 0}, {"ULTRA", "PRO", 11},
	} {
		if got := tierPreferenceGroup(tc.tier, tc.active); got != tc.want {
			t.Errorf("%s/%s =%d want%d", tc.active, tc.tier, got, tc.want)
		}
	}
}
func referenceCandidate(email, tier string, index int, short, week float64) CandidateAccount {
	return CandidateAccount{Email: email, Tier: tier, Index: index, Evaluation: ModelQuotaEvaluation{FiveHourStatus: CycleStatusHealthy, WeeklyStatus: CycleStatusHealthy, FiveHourFraction: short, WeeklyFraction: week}}
}
func TestReferenceSelectionOrder(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b CandidateAccount
		want string
	}{
		{"weekly", referenceCandidate("B", "PRO", 0, .2, .1), referenceCandidate("C", "PRO", 1, 1, .9), "B"},
		{"active-tier", referenceCandidate("P", "PRO", 0, .8, .8), referenceCandidate("U", "ULTRA", 1, .8, .8), "P"},
		{"store-order", referenceCandidate("z", "PRO", 0, .8, .8), referenceCandidate("a", "PRO", 1, .8, .8), "z"},
		{"short-tie", referenceCandidate("B", "PRO", 0, .2, .8), referenceCandidate("C", "PRO", 1, .9, .8), "C"},
		{"epsilon", referenceCandidate("B", "PRO", 0, .9, .80005), referenceCandidate("C", "PRO", 1, .2, .8), "B"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := []CandidateAccount{tc.a, tc.b}
			SortCandidatesBurnDownWithTier(x, "PRO")
			if x[0].Email != tc.want {
				t.Fatalf("selected %s want%s", x[0].Email, tc.want)
			}
		})
	}
	a, b := referenceCandidate("unknown", "PRO", 0, 1, -1), referenceCandidate("known", "PRO", 1, .1, .8)
	a.Evaluation.WeeklyStatus = CycleStatusUnknown
	x := []CandidateAccount{a, b}
	SortCandidatesBurnDownWithTier(x, "PRO")
	if x[0].Email != "known" {
		t.Fatal("unknown weekly preferred")
	}
}
func TestReferenceTwoPercentBoundary(t *testing.T) {
	for _, fraction := range []float64{0, .019999, .02, .020001, .8} {
		for _, weekly := range []bool{false, true} {
			b := telemetry.ModelQuotaBucket{ModelID: "gemini", WeeklyKnown: weekly, WeeklyFraction: fraction, FiveHourKnown: !weekly, FiveHourFraction: fraction}
			q := &telemetry.AccountQuotaData{Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Tier: "PRO", Gemini: b}
			got := EvaluateAccountQuotaWithAlias(q, "gemini-pro", "", "")
			if got.ShouldSwitch != (fraction <= .02) {
				t.Fatalf("fraction%f weekly%v %+v", fraction, weekly, got)
			}
		}
	}
	q := &telemetry.AccountQuotaData{Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Tier: "FREE", Gemini: telemetry.ModelQuotaBucket{ModelID: "gemini", FiveHourKnown: true, FiveHourFraction: 0, WeeklyKnown: true, WeeklyFraction: .8}}
	if got := EvaluateAccountQuotaWithAlias(q, "gemini-pro", "", ""); got.ShouldSwitch || got.FiveHourStatus != CycleStatusNotApplicable {
		t.Fatalf("FREE %+v", got)
	}
	frac := .01
	q.Tier = "PRO"
	q.Gemini.FiveHourFraction = .8
	q.Models = []telemetry.ModelQuotaItem{{Name: "gemini-pro", RemainingFraction: &frac}}
	if got := EvaluateAccountQuotaWithAlias(q, "gemini-pro", "", ""); !got.ShouldSwitch || got.ReasonCode != "model_item_depleted" {
		t.Fatalf("model %+v", got)
	}
}
func policyController(t *testing.T) *AutomationController {
	t.Helper()
	c := &AutomationController{ctx: context.Background(), cache: telemetry.NewQuotaCache(""), statusChan: make(chan StatusEvent, 50), gate: NewSwitchGate(fmt.Sprintf("switchacc-policy-%d", time.Now().UnixNano()))}
	c.activeThreadsFn = func(context.Context) ([]reloader.ActiveThread, error) { return nil, nil }
	c.enabled.Store(true)
	c.clientFinder = func(context.Context) (*connector.Client, error) { return nil, errors.New("offline") }
	ov := &manager.AccountOverview{ActiveEmail: "a"}
	for _, email := range []string{"a", "b", "c"} {
		ov.Accounts = append(ov.Accounts, manager.AccountDisplayItem{Email: email, HasToken: true, Status: "on"})
		c.cache.Update(&telemetry.AccountQuotaData{Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Email: email, Tier: "PRO", Claude: telemetry.ModelQuotaBucket{ModelID: "claude", FiveHourKnown: true, FiveHourFraction: .8, WeeklyKnown: true, WeeklyFraction: .8}, Gemini: telemetry.ModelQuotaBucket{ModelID: "gemini", WeeklyKnown: true, WeeklyFraction: .8, FiveHourKnown: true, FiveHourFraction: .8}})
	}
	c.overviewFn = func(context.Context) (*manager.AccountOverview, error) { return ov, nil }
	c.switchFn = func(context.Context, string, manager.SwitchOptions) (*manager.SwitchResult, error) {
		return &manager.SwitchResult{Success: true}, nil
	}
	c.preflightFn = func(_ context.Context, email string) (*telemetry.AccountQuotaData, error) {
		q, _ := c.cache.Get(email)
		return q, nil
	}
	return c
}
func TestReferencePreflight(t *testing.T) {
	for _, failure := range []string{"network", "depleted", "auth", "stale", "co-model"} {
		t.Run(failure, func(t *testing.T) {
			c := policyController(t)
			var checked, switched []string
			c.preflightFn = func(_ context.Context, email string) (*telemetry.AccountQuotaData, error) {
				checked = append(checked, email)
				q, _ := c.cache.Get(email)
				if email == "b" {
					switch failure {
					case "network":
						return nil, errors.New("network")
					case "depleted":
						q.Gemini.WeeklyFraction = .02
					case "auth":
						q.Status = telemetry.QuotaStatusUnauthorized
					case "stale":
						q.QuotaSummaryStale = true
					case "co-model":
						q.Claude = telemetry.ModelQuotaBucket{ModelID: "claude", WeeklyKnown: true, WeeklyFraction: 0}
					}
				} else {
					q.Claude = telemetry.ModelQuotaBucket{ModelID: "claude", WeeklyKnown: true, WeeklyFraction: .8, FiveHourKnown: true, FiveHourFraction: .8}
				}
				return q, nil
			}
			c.switchFn = func(_ context.Context, email string, _ manager.SwitchOptions) (*manager.SwitchResult, error) {
				switched = append(switched, email)
				return &manager.SwitchResult{Success: true}, nil
			}
			d := &SwitchDecision{ShouldSwitch: true, TriggerModelID: "gemini-pro"}
			if failure == "co-model" {
				d.CoActiveModels = []string{"claude-sonnet"}
			}
			if err := c.triggerSwitch(context.Background(), d); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(checked, []string{"b", "c"}) || !reflect.DeepEqual(switched, []string{"c"}) {
				t.Fatalf("checked%v switched%v", checked, switched)
			}
		})
	}
}
func TestReferenceBusyRetryAndCancellation(t *testing.T) {
	c := policyController(t)
	c.switchRetryDelay = 20 * time.Millisecond
	c.gate.inProcSem <- struct{}{}
	done := make(chan struct{})
	go func() { time.Sleep(10 * time.Millisecond); <-c.gate.inProcSem; close(done) }()
	n := 0
	c.switchFn = func(context.Context, string, manager.SwitchOptions) (*manager.SwitchResult, error) {
		n++
		return &manager.SwitchResult{}, nil
	}
	c.switchWithRetry(context.Background(), &SwitchDecision{ShouldSwitch: true, TriggerModelID: "gemini-pro"})
	<-done
	if n != 1 {
		t.Fatalf("switches %d", n)
	}
	c.gate.inProcSem <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.switchWithRetry(ctx, &SwitchDecision{ShouldSwitch: true})
	<-c.gate.inProcSem
	if n != 1 {
		t.Fatal("switched after cancellation")
	}
}
func TestReferenceNoBackupSafetyStop(t *testing.T) {
	c := policyController(t)
	c.overviewFn = func(context.Context) (*manager.AccountOverview, error) {
		return &manager.AccountOverview{ActiveEmail: "a"}, nil
	}
	c.triggerSwitch(context.Background(), &SwitchDecision{ShouldSwitch: true, TriggerModelID: "gemini-pro"})
	if c.enabled.Load() || c.pendingDecision != nil {
		t.Fatal("no backup should stop")
	}
}
func TestReferencePartialResultStopsFailover(t *testing.T) {
	c := policyController(t)
	n := 0
	c.switchFn = func(context.Context, string, manager.SwitchOptions) (*manager.SwitchResult, error) {
		n++
		return &manager.SwitchResult{CredentialSwitched: true}, errors.New("reload failed")
	}
	if err := c.triggerSwitch(context.Background(), &SwitchDecision{ShouldSwitch: true, TriggerModelID: "gemini-pro"}); err == nil {
		t.Fatal("lost reload error")
	}
	if n != 1 {
		t.Fatal("switched again after credentials changed")
	}
}

func TestReferenceEvaluationDeadline(t *testing.T) {
	c := policyController(t)
	c.pendingDecision = &SwitchDecision{ShouldSwitch: true, ActiveEmail: "a"}
	deadline := make(chan time.Duration, 1)
	c.overviewFn = func(ctx context.Context) (*manager.AccountOverview, error) {
		d, ok := ctx.Deadline()
		if !ok {
			deadline <- 0
		} else {
			deadline <- time.Until(d)
		}
		return nil, errors.New("stop after observing context")
	}
	c.OnTelemetryUpdate(nil)
	select {
	case d := <-deadline:
		if d <= 0 || d > 15*time.Second {
			t.Fatalf("deadline %v", d)
		}
	case <-time.After(time.Second):
		t.Fatal("no evaluation")
	}
}
func TestReferenceBusyAttemptsBounded(t *testing.T) {
	c := policyController(t)
	c.switchRetryDelay = 10 * time.Millisecond
	c.gate.inProcSem <- struct{}{}
	started := time.Now()
	c.switchWithRetry(context.Background(), &SwitchDecision{ShouldSwitch: true, TriggerModelID: "gemini-pro"})
	<-c.gate.inProcSem
	elapsed := time.Since(started)
	if elapsed < 20*time.Millisecond || elapsed > time.Second {
		t.Fatalf("bounded retries %v", elapsed)
	}
}
