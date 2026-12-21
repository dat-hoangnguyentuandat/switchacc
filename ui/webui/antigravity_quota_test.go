package webui

import (
	agtel "switchacc/internal/engines/antigravity/telemetry"
	"testing"
)

func TestQuotaZeroAndAbsentWindows(t *testing.T) {
	b := agtel.ModelQuotaBucket{RemainingFraction: .7, WeeklyFraction: .7}
	short, weekly := antigravityQuotaWindows("gemini", b)
	if short.Percentage != nil || weekly.Percentage == nil || *weekly.Percentage != 70 {
		t.Fatal("weekly-only quota")
	}
	b.FiveHourKnown = true
	short, _ = antigravityQuotaWindows("gemini", b)
	if short.Percentage == nil || *short.Percentage != 0 {
		t.Fatal("zero quota lost")
	}
}
