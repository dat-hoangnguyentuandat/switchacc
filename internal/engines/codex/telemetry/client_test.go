package telemetry

import (
	"math"
	"testing"
	"time"
)

func f64Ptr(v float64) *float64 { return &v }
func i64Ptr(v int64) *int64     { return &v }

func TestParseUsageResponse_WindowClassificationAndWeeklyOnlySentinel(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	c := &quotaClient{nowFunc: func() time.Time { return now }}

	// 1. Standard 5h + 7d windows (even when swapped: 7d in Primary, 5h in Secondary)
	usage := &CodexUsageResponse{
		PlanType: "plus",
		RateLimit: &UsageRateLimit{
			PrimaryWindow: &UsageWindow{
				UsedPercent:        f64Ptr(25.0),
				LimitWindowSeconds: 604800,
				ResetAfterSeconds:  i64Ptr(3600),
			},
			SecondaryWindow: &UsageWindow{
				UsedPercent:        f64Ptr(10.0),
				LimitWindowSeconds: 18000,
				ResetAfterSeconds:  i64Ptr(600),
			},
		},
	}
	d := c.parseUsageResponse(usage, "a@example.com", "acc-1", "gen-1", now)
	if !d.HasData || d.IsWeeklyOnly {
		t.Fatalf("expected HasData=true, IsWeeklyOnly=false; got HasData=%v IsWeeklyOnly=%v", d.HasData, d.IsWeeklyOnly)
	}
	if math.Abs(d.Fraction5h-0.90) > 1e-9 {
		t.Fatalf("expected Fraction5h=0.90, got %v", d.Fraction5h)
	}
	if math.Abs(d.FractionWeek-0.75) > 1e-9 {
		t.Fatalf("expected FractionWeek=0.75, got %v", d.FractionWeek)
	}

	// 2. Weekly-only plan: Fraction5h must stay -1.0 (sentinel), NOT overwritten with FractionWeek
	weeklyOnly := &CodexUsageResponse{
		PlanType: "free",
		RateLimit: &UsageRateLimit{
			PrimaryWindow: &UsageWindow{
				UsedPercent:        f64Ptr(40.0),
				LimitWindowSeconds: 604750, // within 604800 ± 60
				ResetAt:            i64Ptr(1800000000),
			},
		},
	}
	dw := c.parseUsageResponse(weeklyOnly, "b@example.com", "acc-2", "gen-2", now)
	if !dw.HasData || !dw.IsWeeklyOnly {
		t.Fatalf("expected HasData=true, IsWeeklyOnly=true; got HasData=%v IsWeeklyOnly=%v", dw.HasData, dw.IsWeeklyOnly)
	}
	if dw.Fraction5h != -1.0 {
		t.Fatalf("expected Fraction5h=-1.0 sentinel on weekly-only plan, got %v", dw.Fraction5h)
	}
	if math.Abs(dw.FractionWeek-0.60) > 1e-9 {
		t.Fatalf("expected FractionWeek=0.60, got %v", dw.FractionWeek)
	}
	if dw.ResetWeek.Unix() != 1800000000 {
		t.Fatalf("expected ResetWeek unix 1800000000, got %v", dw.ResetWeek.Unix())
	}

	// 3. Unrecognized window durations => HasData=false, both -1.0, ErrorCode="no_data"
	unknown := &CodexUsageResponse{
		RateLimit: &UsageRateLimit{
			PrimaryWindow: &UsageWindow{
				UsedPercent:        f64Ptr(50.0),
				LimitWindowSeconds: 3600,
			},
		},
	}
	du := c.parseUsageResponse(unknown, "c@example.com", "acc-3", "gen-3", now)
	if du.HasData || du.ErrorCode != "no_data" || du.Fraction5h != -1.0 || du.FractionWeek != -1.0 {
		t.Fatalf("unexpected result for unrecognized window: %+v", du)
	}
}

func TestNormalizeUsageWindow_EdgeCases(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	if f, rt := normalizeUsageWindow(nil, now); f != -1.0 || !rt.IsZero() {
		t.Fatalf("nil window: got (%v, %v)", f, rt)
	}
	if f, _ := normalizeUsageWindow(&UsageWindow{}, now); f != -1.0 {
		t.Fatalf("nil UsedPercent: got %v, want -1.0", f)
	}
	if f, _ := normalizeUsageWindow(&UsageWindow{UsedPercent: f64Ptr(math.NaN())}, now); f != -1.0 {
		t.Fatalf("NaN UsedPercent: got %v, want -1.0", f)
	}
	if f, _ := normalizeUsageWindow(&UsageWindow{UsedPercent: f64Ptr(math.Inf(1))}, now); f != -1.0 {
		t.Fatalf("+Inf UsedPercent: got %v, want -1.0", f)
	}
	if f, _ := normalizeUsageWindow(&UsageWindow{UsedPercent: f64Ptr(150.0)}, now); f != 0.0 {
		t.Fatalf("clamped >100%% used: got %v, want 0.0", f)
	}
	if f, _ := normalizeUsageWindow(&UsageWindow{UsedPercent: f64Ptr(-20.0)}, now); f != 1.0 {
		t.Fatalf("clamped <0%% used: got %v, want 1.0", f)
	}

	// Out-of-range ResetAt falls back to valid ResetAfterSeconds
	f, rt := normalizeUsageWindow(&UsageWindow{
		UsedPercent:       f64Ptr(10.0),
		ResetAt:           i64Ptr(maxValidResetAtUnix + 1),
		ResetAfterSeconds: i64Ptr(120),
	}, now)
	if math.Abs(f-0.90) > 1e-9 || !rt.Equal(now.Add(120*time.Second)) {
		t.Fatalf("ResetAt out-of-range fallback failed: f=%v rt=%v", f, rt)
	}

	// Out-of-range ResetAfterSeconds (> 31622400) yields zero time
	_, rt2 := normalizeUsageWindow(&UsageWindow{
		UsedPercent:       f64Ptr(10.0),
		ResetAt:           i64Ptr(0),
		ResetAfterSeconds: i64Ptr(31622401),
	}, now)
	if !rt2.IsZero() {
		t.Fatalf("expected zero reset time for ResetAfterSeconds > 31622400, got %v", rt2)
	}
}
