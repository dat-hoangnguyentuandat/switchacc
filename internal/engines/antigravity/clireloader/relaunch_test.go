package clireloader

import (
	"context"
	"strings"
	"testing"
	"time"

	"switchacc/internal/engines/antigravity/continuation"
)

func TestResumeSnapshotLaunchesEachActiveConversationOnce(t *testing.T) {
	var launches []LaunchSpec
	r := &Reloader{
		BinaryResolver:   func() string { return "agy.exe" },
		TerminalLauncher: func(_ context.Context, s LaunchSpec) error { launches = append(launches, s); return nil },
		Sleeper:          func(context.Context, time.Duration) error { return nil },
	}
	instances := []CLIInstance{
		{PID: 1, ConversationID: "A", WorkingDir: "project", PreservedFlags: []string{"--model", "test"}},
		{PID: 2, ConversationID: "idle"},
		{PID: 3, ConversationID: "a"},
	}
	summary := r.ResumeSnapshot(context.Background(), instances, []continuation.ActiveThread{
		{ThreadID: "a"}, {ThreadID: "A"}, {ThreadID: "B"},
	}, "resume")
	if summary.SuccessCount != 2 || summary.TotalThreads != 2 || len(launches) != 4 {
		t.Fatalf("launches=%d summary=%+v", len(launches), summary)
	}
	if launches[0].WorkingDir != "project" || strings.Join(launches[0].Args, " ") != "--model test --conversation A -i resume" {
		t.Fatal("matched terminal lost arguments")
	}
	if strings.Join(launches[1].Args, " ") != "--conversation B -i resume" {
		t.Fatal("snapshot-only conversation lost")
	}
	for _, s := range launches[2:] {
		if strings.Contains(strings.Join(s.Args, " "), "-i ") {
			t.Fatal("duplicate or inactive conversation resumed")
		}
	}
}
