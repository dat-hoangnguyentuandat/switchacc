package automation

import (
	"context"
	"errors"
	"fmt"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/manager"
	"switchacc/internal/engines/antigravity/telemetry"
	"testing"
	"time"
)

func TestFailoverAndPartialSwitch(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprint(partial), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cache := telemetry.NewQuotaCache("")
			ov := &manager.AccountOverview{ActiveEmail: "a"}
			for _, email := range []string{"a", "b", "c", "d"} {
				ov.Accounts = append(ov.Accounts, manager.AccountDisplayItem{Email: email, HasToken: true, Status: "on"})
				cache.Update(&telemetry.AccountQuotaData{Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Email: email, LastUpdated: time.Now(), Gemini: telemetry.ModelQuotaBucket{ModelID: "gemini", FiveHourKnown: true, FiveHourFraction: .8, WeeklyKnown: true, WeeklyFraction: .8}})
			}
			c := &AutomationController{cache: cache, ctx: ctx, statusChan: make(chan StatusEvent, 20), gate: NewSwitchGate(fmt.Sprintf("switchacc-test-%d", time.Now().UnixNano()))}
			c.preflightFn = func(_ context.Context, email string) (*telemetry.AccountQuotaData, error) {
				q, _ := c.cache.Get(email)
				return q, nil
			}
			c.enabled.Store(true)
			c.clientFinder = func(context.Context) (*connector.Client, error) { return nil, errors.New("offline") }
			c.overviewFn = func(context.Context) (*manager.AccountOverview, error) { return ov, nil }
			var calls []string
			c.switchFn = func(_ context.Context, email string, _ manager.SwitchOptions) (*manager.SwitchResult, error) {
				calls = append(calls, email)
				if len(calls) == 1 {
					if partial {
						ov.ActiveEmail = email
					}
					return nil, errors.New("failed")
				}
				return &manager.SwitchResult{Success: true}, nil
			}
			c.triggerSwitch(ctx, &SwitchDecision{ShouldSwitch: true, ActiveEmail: "a", TriggerModelID: "gemini-pro"})
			want := 2
			if partial {
				want = 1
			}
			if len(calls) != want || calls[0] != "b" {
				t.Fatalf("calls %v", calls)
			}
		})
	}
}
func TestStandbyRetriedByTelemetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &AutomationController{ctx: ctx, statusChan: make(chan StatusEvent, 20), cache: telemetry.NewQuotaCache(""), gate: NewSwitchGate(fmt.Sprintf("switchacc-standby-%d", time.Now().UnixNano()))}
	c.preflightFn = func(_ context.Context, email string) (*telemetry.AccountQuotaData, error) {
		q, _ := c.cache.Get(email)
		return q, nil
	}
	c.enabled.Store(true)
	ov := &manager.AccountOverview{ActiveEmail: "a", Accounts: []manager.AccountDisplayItem{{Email: "a", HasToken: true, Status: "on"}, {Email: "b", HasToken: true, Status: "on"}}}
	c.overviewFn = func(context.Context) (*manager.AccountOverview, error) { return ov, nil }
	c.clientFinder = func(context.Context) (*connector.Client, error) { return nil, errors.New("offline") }
	switched := make(chan string, 1)
	c.switchFn = func(_ context.Context, email string, _ manager.SwitchOptions) (*manager.SwitchResult, error) {
		switched <- email
		return &manager.SwitchResult{Success: true}, nil
	}
	c.triggerSwitch(ctx, &SwitchDecision{ShouldSwitch: true, ActiveEmail: "a", TriggerModelID: "gemini-pro", TriggerConversationID: "thread"})
	if c.pendingDecision == nil {
		t.Fatal("standby request lost")
	}
	c.cache.Update(&telemetry.AccountQuotaData{Models: []telemetry.ModelQuotaItem{{Name: "gemini-pro", QuotaInfoMissing: true}, {Name: "claude-sonnet", QuotaInfoMissing: true}}, Email: "b", LastUpdated: time.Now(), Gemini: telemetry.ModelQuotaBucket{ModelID: "gemini", WeeklyKnown: true, WeeklyFraction: .6, FiveHourKnown: true, FiveHourFraction: .6}})
	c.OnTelemetryUpdate(nil)
	select {
	case email := <-switched:
		if email != "b" {
			t.Fatal(email)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("standby never retried")
	}
}
