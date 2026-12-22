package webui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"switchacc/internal/core/preferences"
	"switchacc/internal/platform/proc"
	"testing"
	"time"
)

func testLaunchBackend(t *testing.T) (*Backend, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("SWITCHACC_DATA_DIR", dir)
	b := &Backend{agStoreDir: dir, cxStoreDir: dir, prefs: &preferences.UIPreferences{DefaultTerminal: "PowerShell"}}
	b.launchOps = &launchOperations{
		candidates: func(_ string, desktop bool) []string {
			if desktop {
				return []string{filepath.Join(dir, "Antigravity.exe")}
			}
			return []string{filepath.Join(dir, "agy.exe")}
		},
		exists:    func(string) bool { return true },
		lookPath:  func(s string) (string, error) { return filepath.Join(dir, s), nil },
		processes: func() ([]proc.ProcessInfo, error) { return nil, nil },
		timeout:   5 * time.Millisecond, timeStep: time.Millisecond,
	}
	return b, dir
}
func TestLaunchDesktopAndFallback(t *testing.T) {
	for _, desktop := range []bool{true, false} {
		t.Run(map[bool]string{true: "desktop", false: "fallback"}[desktop], func(t *testing.T) {
			b, dir := testLaunchBackend(t)
			started := false
			var spec launchSpec
			b.launchOps.exists = func(path string) bool { return desktop || !strings.HasSuffix(path, "Antigravity.exe") }
			b.launchOps.start = func(s launchSpec) error { started = true; spec = s; return nil }
			b.launchOps.processes = func() ([]proc.ProcessInfo, error) {
				if !started {
					return nil, nil
				}
				name := "agy.exe"
				if desktop {
					name = "Antigravity.exe"
				}
				return []proc.ProcessInfo{{PID: 42, ExePath: filepath.Join(dir, name)}}, nil
			}
			w := httptest.NewRecorder()
			b.handleLaunchApp(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"target":"ag"}`)))
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if desktop && filepath.Base(spec.Binary) != "Antigravity.exe" {
				t.Fatal("wrong desktop")
			}
			if !desktop && !strings.Contains(strings.Join(spec.Args, " "), filepath.Join(dir, "agy.exe")) {
				t.Fatalf("CLI path missing %+v", spec)
			}
		})
	}
}
func TestLaunchNeverReportsFalseSuccess(t *testing.T) {
	for _, kind := range []string{"start-failed", "cli-missing", "no-new-cli", "lookup-failed", "account-unavailable"} {
		t.Run(kind, func(t *testing.T) {
			b, dir := testLaunchBackend(t)
			b.launchOps.exists = func(s string) bool { return !strings.HasSuffix(s, "Antigravity.exe") && kind != "lookup-failed" }
			if kind == "lookup-failed" {
				b.launchOps.lookPath = func(string) (string, error) { return "", errors.New("not found") }
			}
			b.launchOps.start = func(launchSpec) error {
				if kind == "start-failed" {
					return errors.New("start failed")
				}
				return nil
			}
			b.launchOps.processes = func() ([]proc.ProcessInfo, error) {
				if kind == "no-new-cli" {
					return []proc.ProcessInfo{{PID: 1, StartNano: 1, ExePath: filepath.Join(dir, "agy.exe")}}, nil
				}
				return nil, nil
			}
			body := `{"target":"ag"}`
			if kind == "account-unavailable" {
				body = `{"target":"ag","email":"a@example.invalid"}`
			}
			w := httptest.NewRecorder()
			b.handleLaunchApp(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
			if w.Code == 200 || strings.Contains(w.Body.String(), `"ok":true`) {
				t.Fatalf("false success %d %s", w.Code, w.Body.String())
			}
		})
	}
}
func TestVerifiedLaunchDetectsNewPIDInstance(t *testing.T) {
	b, dir := testLaunchBackend(t)
	started := false
	b.launchOps.start = func(launchSpec) error { started = true; return nil }
	b.launchOps.processes = func() ([]proc.ProcessInfo, error) {
		stamp := int64(1)
		if started {
			stamp = 2
		}
		return []proc.ProcessInfo{{PID: 42, StartNano: stamp, ExePath: filepath.Join(dir, "agy.exe")}}, nil
	}
	w := httptest.NewRecorder()
	b.handleOpenTerminal(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"target":"ag"}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
func TestTerminalArgumentMatrix(t *testing.T) {
	b, dir := testLaunchBackend(t)
	op := b.launchOperations()
	binary := filepath.Join(dir, "O'Brien; Space", "agy.exe")
	for _, term := range []string{"cmd", "pwsh", "wt", "PowerShell"} {
		spec, err := terminalLaunchSpec(op, term, dir, "", binary)
		if err != nil {
			t.Fatal(err)
		}
		if spec.Directory != dir {
			t.Fatal("working directory changed")
		}
		switch term {
		case "cmd":
			if !strings.Contains(spec.CommandLine, `""`+binary+`""`) || !spec.Console {
				t.Fatalf("CMD %+v", spec)
			}
		case "wt":
			if spec.VerifyBinary != filepath.Join(dir, "powershell.exe") || !strings.Contains(strings.Join(spec.Args, " "), `\;`) {
				t.Fatalf("WT escaping %+v", spec)
			}
		default:
			if !strings.Contains(strings.Join(spec.Args, " "), "O''Brien; Space") {
				t.Fatalf("PowerShell quoting %+v", spec)
			}
		}
	}
}
func TestAccountSwitchAndLaunchOrder(t *testing.T) {
	for _, switchFails := range []bool{false, true} {
		var steps []string
		err := ensureLaunchAccount(context.Background(), " B@example.invalid ",
			func(context.Context) (string, error) {
				steps = append(steps, "current")
				return "a@example.invalid", nil
			},
			func(_ context.Context, email string) error {
				steps = append(steps, "switch:"+email)
				if switchFails {
					return errors.New("switch failed")
				}
				return nil
			},
			func() error { steps = append(steps, "launch"); return nil })
		want := []string{"current", "switch:B@example.invalid", "launch"}
		if switchFails {
			want = want[:2]
			if err == nil {
				t.Fatal("switch error lost")
			}
		} else if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(steps, want) {
			t.Fatalf("order%v", steps)
		}
	}
	n := 0
	if err := ensureLaunchAccount(context.Background(), "A", func(context.Context) (string, error) { return " a ", nil }, func(context.Context, string) error { t.Fatal("switched current account"); return nil }, func() error { n++; return nil }); err != nil || n != 1 {
		t.Fatal("current account did not launch")
	}
}
func TestLaunchRejectsMalformedAndUnknownTargets(t *testing.T) {
	b, _ := testLaunchBackend(t)
	for _, handler := range []http.HandlerFunc{b.handleLaunchApp, b.handleOpenTerminal} {
		for _, body := range []string{"{", `{"target":"unknown"}`} {
			w := httptest.NewRecorder()
			handler(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
			if w.Code != 400 {
				t.Fatalf("status %d", w.Code)
			}
		}
	}
}

func TestDesktopMayReuseExistingInstance(t *testing.T) {
	b, dir := testLaunchBackend(t)
	started := false
	b.launchOps.processes = func() ([]proc.ProcessInfo, error) {
		return []proc.ProcessInfo{{PID: 1, StartNano: 1, ExePath: filepath.Join(dir, "Antigravity.exe")}}, nil
	}
	b.launchOps.start = func(launchSpec) error { started = true; return nil }
	w := httptest.NewRecorder()
	b.handleLaunchApp(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"target":"ag"}`)))
	if !started || w.Code != 200 {
		t.Fatalf("existing instance %d %s", w.Code, w.Body.String())
	}
}
func TestAccountLookupFailurePreventsLaunch(t *testing.T) {
	launch := false
	err := ensureLaunchAccount(context.Background(), "a", func(context.Context) (string, error) { return "", errors.New("lookup failed") }, func(context.Context, string) error { t.Fatal("switched without identity"); return nil }, func() error { launch = true; return nil })
	if err == nil || launch {
		t.Fatal("launched without account check")
	}
}
func TestCLIPathOverrideDoesNotNeedPATH(t *testing.T) {
	b, dir := testLaunchBackend(t)
	binary, err := b.launchOperations().resolveCLI("ag")
	if err != nil || binary != filepath.Join(dir, "agy.exe") {
		t.Fatalf("%s %v", binary, err)
	}
	b.launchOps.lookPath = func(string) (string, error) {
		t.Fatal("CLI resolver consulted PATH despite configured executable")
		return "", nil
	}
	if _, err = b.launchOperations().resolveCLI("ag"); err != nil {
		t.Fatal(err)
	}
}
