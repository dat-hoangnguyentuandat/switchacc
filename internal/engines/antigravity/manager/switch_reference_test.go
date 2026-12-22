package manager

import (
	"context"
	"errors"
	"switchacc/internal/engines/antigravity/clireloader"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/platform/proc"
	"testing"
	"time"
)

func TestReferenceSwitchErrorContinuation(t *testing.T) {
	m, _ := newTestManager(t)
	m.desktopRunningFn = func(context.Context) bool { return false }
	m.continuation = nil
	m.cliContinuation = nil
	const email = "next@example.invalid"
	if err := m.store.SaveAccount(email, &model.TokenData{Email: email, AccessToken: "fake", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	stopped, launched, waited := false, false, false
	m.cliReloader = &clireloader.Reloader{
		CLIDataDir: t.TempDir(),
		ProcessLister: func() ([]proc.ProcessInfo, error) {
			if stopped {
				return nil, nil
			}
			return []proc.ProcessInfo{{PID: 12345, ExeName: "agy.exe", ExePath: "agy.exe"}}, nil
		},
		ProcessKiller:    func(context.Context, int, time.Duration) error { stopped = true; return nil },
		BinaryResolver:   func() string { return "agy.exe" },
		WorkingDirReader: func(int) string { return t.TempDir() },
		Sleeper: func(_ context.Context, d time.Duration) error {
			if d == time.Second {
				waited = true
			}
			return nil
		},
		TerminalLauncher: func(_ context.Context, s clireloader.LaunchSpec) error {
			launched = true
			for i, arg := range s.Args {
				if arg == "-i" && i+1 < len(s.Args) && s.Args[i+1] == "continue test" {
					return nil
				}
			}
			t.Errorf("continuation prompt missing %v", s.Args)
			return nil
		},
	}
	m.wincredVerifier = func(*model.TokenData) error { return errors.New("verify failed") }
	res, err := m.SwitchAccountWithOptions(context.Background(), email, SwitchOptions{FallbackPrompt: "continue test", TimelineDir: t.TempDir()})
	if err == nil || res == nil || !res.CredentialSwitched || res.Success {
		t.Fatalf("partial result %+v %v", res, err)
	}
	if !stopped || !waited || !launched {
		t.Fatalf("stop=%v wait=%v launch=%v", stopped, waited, launched)
	}
}
