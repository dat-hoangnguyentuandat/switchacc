package clireloader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/platform/proc"
	"testing"
	"time"
)

func TestResumeMultipleTerminalsAndSnapshotMetadata(t *testing.T) {
	var specs []LaunchSpec
	r := &Reloader{BinaryResolver: func() string { return "agy.exe" }, TerminalLauncher: func(_ context.Context, s LaunchSpec) error { specs = append(specs, s); return nil }, Sleeper: func(context.Context, time.Duration) error { return nil }}
	instances := []CLIInstance{
		{PID: 1, ConversationID: "A", WorkingDir: "project A", TerminalKind: TerminalPwsh, PreservedFlags: []string{"--model", "original"}},
		{PID: 2, ConversationID: "B", WorkingDir: "project B", TerminalKind: TerminalCmd},
		{PID: 3, ConversationID: "idle", TerminalKind: TerminalPowerShell},
		{PID: 3, ConversationID: "idle", TerminalKind: TerminalPowerShell},
	}
	sum := r.ResumeSnapshot(context.Background(), instances, []continuation.ActiveThread{
		{ThreadID: "a"}, {ThreadID: "A"}, {ThreadID: "B"},
		{ThreadID: "C", Project: "project C", Model: "gemini-pro"},
		{ThreadID: "D", Project: "project D", Model: "MODEL_PLACEHOLDER_TEST"},
	}, "resume")
	if sum.TotalThreads != 4 || sum.SuccessCount != 4 || sum.FailedCount != 0 || len(specs) != 5 {
		t.Fatalf("summary%+v launches%v", sum, specs)
	}
	if specs[0].TerminalKind != TerminalPwsh || specs[0].WorkingDir != "project A" || !reflect.DeepEqual(specs[0].Args, []string{"--model", "original", "--conversation", "A", "-i", "resume"}) {
		t.Fatalf("first %+v", specs[0])
	}
	if specs[1].TerminalKind != TerminalCmd || specs[1].WorkingDir != "project B" {
		t.Fatal("CMD session changed")
	}
	if specs[2].WorkingDir != "project C" || !reflect.DeepEqual(specs[2].Args, []string{"--model", "gemini-pro", "--conversation", "C", "-i", "resume"}) {
		t.Fatalf("snapshot %+v", specs[2])
	}
	if strings.Contains(strings.Join(specs[3].Args, " "), "--model") {
		t.Fatal("placeholder model restored")
	}
	if strings.Contains(strings.Join(specs[4].Args, " "), " -i ") {
		t.Fatal("idle terminal received work")
	}
}
func TestResumeContinuesAfterOneTerminalFails(t *testing.T) {
	calls := 0
	r := &Reloader{BinaryResolver: func() string { return "agy.exe" }, TerminalLauncher: func(context.Context, LaunchSpec) error {
		calls++
		if calls == 1 {
			return errors.New("terminal unavailable")
		}
		return nil
	}, Sleeper: func(context.Context, time.Duration) error { return nil }}
	sum := r.ResumeSnapshot(context.Background(), nil, []continuation.ActiveThread{{ThreadID: "A"}, {ThreadID: "B"}}, "resume")
	if sum.TotalThreads != 2 || sum.FailedCount != 1 || sum.SuccessCount != 1 || !reflect.DeepEqual(sum.SuccessThreads, []string{"B"}) {
		t.Fatalf("%+v", sum)
	}
}
func TestResumeCancellationDoesNotLaunchWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := &Reloader{TerminalLauncher: func(context.Context, LaunchSpec) error { t.Fatal("launched with cancelled context"); return nil }}
	if n, err := r.RelaunchAndContinue(ctx, []CLIInstance{{ConversationID: "A"}}, "resume"); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("%d %v", n, err)
	}
}
func TestPIDLogFallbackDoesNotUseAnotherSession(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "logs"), 0700); err != nil {
		t.Fatal(err)
	}
	own := "11111111-1111-1111-1111-111111111111"
	other := "22222222-2222-2222-2222-222222222222"
	os.WriteFile(filepath.Join(dir, "logs", "older.log"), []byte("Starting language server process with pid 1234 "+own), 0600)
	os.WriteFile(filepath.Join(dir, "logs", "newer.log"), []byte("Starting language server process with pid 9876 "+other), 0600)
	if got := inspectPIDLogFile(dir, 1234); got != own {
		t.Fatalf("wrong session %s", got)
	}
	if got := inspectPIDLogFile(dir, 55); got != "" {
		t.Fatalf("unmatched process %s", got)
	}
}
func TestTerminalAncestorMatrix(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind TerminalKind
	}{{"pwsh.exe", TerminalPwsh}, {"powershell.exe", TerminalPowerShell}, {"cmd.exe", TerminalCmd}, {"bash.exe", TerminalGitBash}} {
		processes := []proc.ProcessInfo{{PID: 10, ExeName: tc.name}, {PID: 20, ParentPID: 10, ExeName: "agy.exe"}}
		got, pid := ClassifyParentTerminal(processes[1], processes)
		if got != tc.kind || pid != 10 {
			t.Errorf("%s %s %d", tc.name, got, pid)
		}
	}
	got, pid := ClassifyParentTerminal(proc.ProcessInfo{ParentPID: 2}, []proc.ProcessInfo{{PID: 2, ParentPID: 1, ExeName: "pwsh.exe"}, {PID: 1, ExeName: "WindowsTerminal.exe"}})
	if got != TerminalWindowsTerminal || pid != 2 {
		t.Fatal("Windows Terminal ancestor not detected")
	}
}
func TestRelaunchDoesNotRepeatOldInteractivePrompt(t *testing.T) {
	id, _, args := ParseCLICommandLine(`agy.exe --conversation A -i "old task" --model gemini-pro --project "C:\Project One"`)
	if id != "A" || !reflect.DeepEqual(args, []string{"--model", "gemini-pro", "--project", `C:\Project One`}) {
		t.Fatalf("%s %v", id, args)
	}
}

func TestSharedCapturedPIDGetsSeparateSnapshotConversation(t *testing.T) {
	var launches []LaunchSpec
	r := &Reloader{BinaryResolver: func() string { return "agy.exe" }, TerminalLauncher: func(_ context.Context, s LaunchSpec) error { launches = append(launches, s); return nil }, Sleeper: func(context.Context, time.Duration) error { return nil }}
	sum := r.ResumeSnapshot(context.Background(), []CLIInstance{{PID: 1, ConversationID: "A", WorkingDir: "original A"}, {PID: 1, ConversationID: "B", WorkingDir: "original B"}}, []continuation.ActiveThread{{ThreadID: "A"}, {ThreadID: "B", Project: "snapshot B"}}, "resume")
	if sum.SuccessCount != 2 || len(launches) != 2 || launches[1].WorkingDir != "snapshot B" {
		t.Fatalf("%+v %v", sum, launches)
	}
}
