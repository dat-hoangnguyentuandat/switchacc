package browser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode"
)

var (
	ErrDefaultBrowserNotFound = errors.New("default browser not found")
	ErrNoInstalledBrowsers    = errors.New("no installed browsers found")
)

type BrowserInfo struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	ExePath   string   `json:"exe_path"`
	IsDefault bool     `json:"is_default"`
	Args      []string `json:"-"`
}

type Launcher interface {
	GetDefaultBrowser() (*BrowserInfo, error)
	ListInstalledBrowsers() ([]BrowserInfo, error)
	Launch(exePath, targetURL string) error
}

var (
	browserProcessStarterMu sync.RWMutex
	browserProcessStarter   func(exePath string, args []string) error
)

func NewLauncher() Launcher {
	return newPlatformLauncher()
}

func ParseBrowserCommand(raw string) (string, []string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil, errors.New("empty browser command string")
	}

	var exe string
	var rest string

	if strings.HasPrefix(trimmed, "\"") {
		if end := strings.Index(trimmed[1:], "\""); end >= 0 {
			exe = trimmed[1 : 1+end]
			rest = strings.TrimSpace(trimmed[1+end+1:])
		}
	}

	if exe == "" {
		if isRegularExecutable(trimmed) {
			exe = trimmed
		} else if idx := strings.Index(strings.ToLower(trimmed), ".exe"); idx >= 0 {
			exe = strings.TrimSpace(trimmed[:idx+4])
			rest = strings.TrimSpace(trimmed[idx+4:])
		} else {
			fields := strings.Fields(trimmed)
			if len(fields) > 0 {
				exe = fields[0]
				if len(fields) > 1 {
					rest = strings.Join(fields[1:], " ")
				}
			}
		}
	}

	exe = strings.Trim(strings.TrimSpace(exe), "\"")
	if exe == "" {
		return "", nil, errors.New("cannot extract executable from command")
	}

	rawArgs := splitCommandArgs(rest)
	var args []string
	for _, arg := range rawArgs {
		switch arg {
		case "%1", "%L", "%U", "%l", "%s", "%u":
			continue
		default:
			args = append(args, arg)
		}
	}

	return filepath.Clean(exe), args, nil
}

func splitCommandArgs(s string) []string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}

	var args []string
	var cur strings.Builder
	var quote rune

	for _, r := range trimmed {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case unicode.IsSpace(r):
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}

	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func isRegularExecutable(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	info, err := os.Stat(trimmed)
	return err == nil && !info.IsDir()
}

func friendlyBrowserNameFromExe(exePath string) string {
	base := strings.ToLower(filepath.Base(exePath))
	switch {
	case strings.Contains(base, "chrome") && !strings.Contains(base, "chromium"):
		return "Google Chrome"
	case strings.Contains(base, "chromium"):
		return "Chromium"
	case strings.Contains(base, "msedge") || strings.Contains(base, "edge"):
		return "Microsoft Edge"
	case strings.Contains(base, "brave"):
		return "Brave"
	case strings.Contains(base, "firefox"):
		return "Mozilla Firefox"
	case strings.Contains(base, "safari"):
		return "Safari"
	case strings.Contains(base, "arc"):
		return "Arc"
	case strings.Contains(base, "opera"):
		return "Opera"
	case strings.Contains(base, "vivaldi"):
		return "Vivaldi"
	case strings.Contains(base, "coccoc"):
		return "Cốc Cốc"
	case strings.Contains(base, "waterfox"):
		return "Waterfox"
	case strings.Contains(base, "librewolf"):
		return "LibreWolf"
	case strings.Contains(base, "floorp"):
		return "Ablaze Floorp"
	default:
		name := filepath.Base(exePath)
		if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
			name = name[:len(name)-4]
		}
		return name
	}
}

func cleanBrowserID(name, exePath string) string {
	id := strings.ReplaceAll(strings.ToLower(name), " ", "-")
	if id == "" {
		return strings.ToLower(filepath.Base(exePath))
	}
	return id
}

func startBrowserProcess(exePath string, args []string) error {
	browserProcessStarterMu.RLock()
	starter := browserProcessStarter
	browserProcessStarterMu.RUnlock()

	if starter != nil {
		return starter(exePath, args)
	}
	if testing.Testing() && os.Getenv("ANTIGRAVITY_SESSION_LIVE_QA") != "1" {
		return errors.New("browser process launch blocked in test without browserProcessStarter override")
	}
	cmd := exec.Command(exePath, args...)
	return cmd.Start()
}

func IsSafeChromeProfileDir(profileDir string) bool {
	trimmed := strings.TrimSpace(profileDir)
	if trimmed == "" || trimmed != profileDir {
		return false
	}
	if strings.HasPrefix(trimmed, "-") || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\:`) {
		return false
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func isPlatformLauncher(launcher Launcher) bool {
	if launcher == nil {
		return false
	}
	_, ok := launcher.(*WindowsLauncher)
	return ok
}

func isGoogleChromeExecutableName(exePath string) bool {
	trimmed := strings.TrimSpace(exePath)
	if trimmed == "" {
		return false
	}
	normalized := strings.ToLower(strings.ReplaceAll(trimmed, `\`, "/"))
	for _, excluded := range []string{"chromium", "msedge", "microsoft/edge", "brave", "opera", "vivaldi", "coccoc"} {
		if strings.Contains(normalized, excluded) {
			return false
		}
	}

	base := normalized
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	switch strings.ToLower(base) {
	case "chrome.exe", "chrome", "google chrome", "google-chrome", "google-chrome-stable", "google-chrome-beta":
		return true
	default:
		return false
	}
}

func defaultOSChromeCandidates() []string {
	var candidates []string
	for _, envKey := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
		base := strings.TrimSpace(os.Getenv(envKey))
		if base == "" {
			continue
		}
		candidates = append(candidates, filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
	}
	return candidates
}

func FindChromeExecutable(launcher Launcher) string {
	if launcher != nil {
		if installed, err := launcher.ListInstalledBrowsers(); err == nil {
			for _, b := range installed {
				if isGoogleChromeExecutableName(b.ExePath) && isRegularExecutable(b.ExePath) {
					return strings.TrimSpace(b.ExePath)
				}
			}
		}
	}
	if launcher == nil || isPlatformLauncher(launcher) {
		for _, candidate := range defaultOSChromeCandidates() {
			if isGoogleChromeExecutableName(candidate) && isRegularExecutable(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func LaunchChromeOrDefault(launcher Launcher, profileDir, rawURL string) error {
	targetURL := strings.TrimSpace(rawURL)
	lower := strings.ToLower(targetURL)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return fmt.Errorf("invalid browser target URL scheme: %q", rawURL)
	}

	if launcher == nil {
		launcher = NewLauncher()
	}

	trimmedProfile := strings.TrimSpace(profileDir)
	if IsSafeChromeProfileDir(trimmedProfile) {
		if chromeExe := FindChromeExecutable(launcher); chromeExe != "" {
			return startBrowserProcess(chromeExe, []string{"--profile-directory=" + trimmedProfile, targetURL})
		}
	}

	if testing.Testing() && isPlatformLauncher(launcher) && os.Getenv("ANTIGRAVITY_SESSION_LIVE_QA") != "1" {
		return errors.New("default browser launch blocked in test with real platform launcher")
	}

	if def, err := launcher.GetDefaultBrowser(); err == nil && def != nil && strings.TrimSpace(def.ExePath) != "" {
		if err := launcher.Launch(def.ExePath, targetURL); err == nil {
			return nil
		}
	}
	return launcher.Launch("", targetURL)
}

func LaunchDefaultBrowser(launcher Launcher, rawURL string) error {
	targetURL := strings.TrimSpace(rawURL)
	lower := strings.ToLower(targetURL)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return fmt.Errorf("invalid browser target URL scheme: %q", rawURL)
	}

	if launcher == nil {
		launcher = NewLauncher()
	}

	if testing.Testing() && isPlatformLauncher(launcher) && os.Getenv("ANTIGRAVITY_SESSION_LIVE_QA") != "1" {
		return errors.New("default browser launch blocked in test with real platform launcher")
	}

	if def, err := launcher.GetDefaultBrowser(); err == nil && def != nil && strings.TrimSpace(def.ExePath) != "" {
		if err := launcher.Launch(def.ExePath, targetURL); err == nil {
			return nil
		}
	}
	return launcher.Launch("", targetURL)
}
