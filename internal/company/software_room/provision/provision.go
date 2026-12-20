// Reconstructed from ceo-kit.exe (.text 0x1401effe0..0x1401f3260) and switchacc.exe (.text 0x140accce0..0x140ad09c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package provision

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"switchacc/internal/company/software_room/aicontext"
	"switchacc/internal/company/software_room/patcher"
	"switchacc/internal/platform/installstate"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/pathutil"
)

const (
	envSkipSystemMutations = "TCS_PROVISION_SKIP_SYSTEM_MUTATIONS"
	envDisableSelfHeal     = "TCS_DISABLE_SELF_HEAL"
)

// Options configures InstallOrSync and Uninstall.
type Options struct {
	HomeDir     string
	AppDataDir  string
	DesktopDir  string
	InstallRoot string
	BinPath     string
	Out         io.Writer
}

type resolvedOptions struct {
	HomeDir     string
	AppDataDir  string
	DesktopDir  string
	InstallRoot string
	BinPath     string
	Out         io.Writer
}

var (
	hookMu             sync.RWMutex
	logMu              sync.Mutex
	selfHealWG         sync.WaitGroup
	addUserPathHook    = pathutil.AddUserPath
	removeUserPathHook = pathutil.RemoveUserPath
	cleanupLegacyHook  = installstate.CleanupLegacyCEOPluginRegistryKeys
)

func sameCleanPath(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	return strings.EqualFold(ca, cb)
}

func isStrictSubpath(target, base string) bool {
	ct := strings.ToLower(filepath.Clean(strings.TrimSpace(target)))
	cb := strings.ToLower(filepath.Clean(strings.TrimSpace(base)))
	if ct == "" || cb == "" || ct == cb {
		return false
	}
	rel, err := filepath.Rel(cb, ct)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func isDevRepositoryDir(dir string) bool {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(clean, "go.mod")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(clean, ".git")); err != nil {
		return false
	}
	return true
}

func isDevRepositoryExecutable(exePath string) bool {
	clean := paths.CleanAbs(exePath)
	if clean == "" {
		return false
	}
	cur := filepath.Dir(clean)
	for i := 0; i < 4; i++ {
		if isDevRepositoryDir(cur) {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return false
}

func deriveInstallRootFromBinary(binPath string) string {
	clean := paths.CleanAbs(binPath)
	if clean == "" {
		return ""
	}
	dir := filepath.Dir(clean)
	if strings.EqualFold(filepath.Base(dir), "MacOS") {
		contents := filepath.Dir(dir)
		if strings.EqualFold(filepath.Base(contents), "Contents") {
			appBundle := filepath.Dir(contents)
			if strings.HasSuffix(strings.ToLower(appBundle), ".app") {
				return appBundle
			}
		}
	}
	if strings.EqualFold(filepath.Base(dir), "bin") {
		return filepath.Dir(dir)
	}
	return dir
}

func resolveHomeDir(explicit string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return paths.CleanAbs(trimmed), nil
	}
	if strings.TrimSpace(os.Getenv(envSkipSystemMutations)) != "" {
		for _, k := range []string{"HOME", "USERPROFILE"} {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				return paths.CleanAbs(v), nil
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	home = strings.TrimSpace(home)
	if home == "" {
		return "", errors.New("resolve user home directory: empty home path")
	}
	return paths.CleanAbs(home), nil
}

func resolveOptions(opts Options, requireBin bool) (resolvedOptions, error) {
	home, err := resolveHomeDir(opts.HomeDir)
	if err != nil {
		return resolvedOptions{}, err
	}

	appData := strings.TrimSpace(opts.AppDataDir)
	if appData == "" {
		envAppData := strings.TrimSpace(os.Getenv("APPDATA"))
		if envAppData != "" && (isStrictSubpath(envAppData, home) || !isStrictSubpath(home, os.TempDir())) {
			appData = paths.CleanAbs(envAppData)
		} else {
			appData = paths.CleanAbs(filepath.Join(home, "AppData", "Roaming"))
		}
	} else {
		appData = paths.CleanAbs(appData)
	}

	desktop := strings.TrimSpace(opts.DesktopDir)
	if desktop == "" {
		desktop = paths.DesktopDirForHome(home)
		if strings.TrimSpace(desktop) == "" {
			desktop = paths.CleanAbs(filepath.Join(home, "Desktop"))
		}
	} else {
		desktop = paths.CleanAbs(desktop)
	}

	binPath := paths.CleanAbs(opts.BinPath)
	installRoot := paths.CleanAbs(opts.InstallRoot)

	if installRoot == "" && binPath != "" {
		installRoot = deriveInstallRootFromBinary(binPath)
	}
	if binPath == "" {
		if exe, err := os.Executable(); err == nil && !isDevRepositoryExecutable(exe) {
			if strings.EqualFold(filepath.Base(exe), "ceo-kit.exe") {
				binPath = paths.CleanAbs(exe)
				if installRoot == "" {
					installRoot = deriveInstallRootFromBinary(binPath)
				}
			}
		}
	}
	if installRoot == "" {
		installRoot = paths.InstallRootDir()
	}
	if binPath == "" {
		binPath = paths.CeoKitBinaryPath(installRoot)
	}

	if installRoot == "" {
		return resolvedOptions{}, errors.New("provision: empty installation root")
	}
	if isDevRepositoryDir(installRoot) {
		return resolvedOptions{}, fmt.Errorf("provision: refusing to operate on source repository root %s", installRoot)
	}
	if requireBin && binPath == "" {
		return resolvedOptions{}, errors.New("provision: empty ceo-kit binary path")
	}

	return resolvedOptions{
		HomeDir:     home,
		AppDataDir:  appData,
		DesktopDir:  desktop,
		InstallRoot: installRoot,
		BinPath:     binPath,
		Out:         opts.Out,
	}, nil
}

func mcpTargetsForHome(home, appData string) []patcher.Target {
	return patcher.GlobalTargetsForHome(home, appData)
}

func runAddUserPath(dir string) error {
	hookMu.RLock()
	fn := addUserPathHook
	hookMu.RUnlock()
	if strings.TrimSpace(os.Getenv(envSkipSystemMutations)) != "" {
		return nil
	}
	return fn(dir)
}

func runRemoveUserPath(dir string) error {
	hookMu.RLock()
	fn := removeUserPathHook
	hookMu.RUnlock()
	if strings.TrimSpace(os.Getenv(envSkipSystemMutations)) != "" {
		return nil
	}
	return fn(dir)
}

func runCleanupLegacySystem() error {
	hookMu.RLock()
	fn := cleanupLegacyHook
	hookMu.RUnlock()
	if strings.TrimSpace(os.Getenv(envSkipSystemMutations)) != "" {
		return nil
	}
	return fn()
}

// InstallOrSync configures user PATH, IDE MCP configs, MCP instructions, and cleans legacy artifacts.
func InstallOrSync(ctx context.Context, opts Options) error {
	resolved, err := resolveOptions(opts, true)
	if err != nil {
		return err
	}
	return installstate.WithInstallation(ctx, resolved.InstallRoot, func() error {
		binDir := filepath.Dir(resolved.BinPath)
		installstate.PruneRetiredEngines(binDir)

		var errs []error
		if err := runAddUserPath(binDir); err != nil {
			errs = append(errs, fmt.Errorf("update user PATH: %w", err))
		}
		_ = runRemoveUserPath(filepath.Join(resolved.HomeDir, ".ceo-plugin", "bin"))

		targets := mcpTargetsForHome(resolved.HomeDir, resolved.AppDataDir)
		results, patchErr := patcher.Apply(ctx, patcher.Options{
			BinPath: resolved.BinPath,
			Remove:  false,
			Targets: targets,
		})
		for _, r := range results {
			if resolved.Out != nil {
				errStr := ""
				if r.Err != nil {
					errStr = r.Err.Error()
				}
				_, _ = fmt.Fprintf(resolved.Out, "%s: %s %s %s\n", r.Target.Name, r.Status, r.Target.Path, errStr)
			}
		}
		if patchErr != nil {
			errs = append(errs, fmt.Errorf("configure IDE MCP targets: %w", patchErr))
		}

		instrTargets := aicontext.DefaultInstructionTargets(resolved.HomeDir, resolved.AppDataDir)
		if err := aicontext.ExportMCPInstructions(instrTargets, resolved.Out); err != nil {
			errs = append(errs, fmt.Errorf("export MCP instructions: %w", err))
		}

		if err := purgeLegacyArtifactsInternal(resolved); err != nil {
			errs = append(errs, fmt.Errorf("purge legacy CEO Plugin artifacts: %w", err))
		}

		return errors.Join(errs...)
	})
}

// Uninstall unpatches IDE MCP configs, removes exported MCP instructions, and removes binDir from user PATH.
func Uninstall(ctx context.Context, opts Options) error {
	resolved, err := resolveOptions(opts, false)
	if err != nil {
		return err
	}
	if isDevRepositoryDir(resolved.InstallRoot) {
		return fmt.Errorf("provision: refusing to operate on source repository root %s", resolved.InstallRoot)
	}
	return installstate.WithInstallation(ctx, resolved.InstallRoot, func() error {
		var errs []error

		var (
			results  []patcher.TargetResult
			patchErr error
		)
		if strings.TrimSpace(resolved.HomeDir) != "" {
			targets := mcpTargetsForHome(resolved.HomeDir, resolved.AppDataDir)
			results, patchErr = patcher.Apply(ctx, patcher.Options{
				Remove:  true,
				Targets: targets,
			})
		} else {
			results, patchErr = patcher.UnpatchGlobalConfig(ctx)
		}
		for _, r := range results {
			if resolved.Out != nil {
				errStr := ""
				if r.Err != nil {
					errStr = r.Err.Error()
				}
				_, _ = fmt.Fprintf(resolved.Out, "%s: %s %s %s\n", r.Target.Name, r.Status, r.Target.Path, errStr)
			}
		}
		if patchErr != nil {
			errs = append(errs, fmt.Errorf("unpatch IDE MCP targets: %w", patchErr))
		}

		instrTargets := aicontext.DefaultInstructionTargets(resolved.HomeDir, resolved.AppDataDir)
		if err := aicontext.RemoveMCPInstructions(instrTargets, resolved.Out); err != nil {
			errs = append(errs, fmt.Errorf("remove MCP instructions: %w", err))
		}

		if resolved.BinPath != "" {
			binDir := filepath.Dir(resolved.BinPath)
			installstate.PruneRetiredEngines(binDir)
			if err := runRemoveUserPath(binDir); err != nil {
				errs = append(errs, fmt.Errorf("remove user PATH: %w", err))
			}
		}

		return errors.Join(errs...)
	})
}

func resolveProvisionLogDir(installRoot, homeDir string) string {
	cleanRoot := paths.CleanAbs(installRoot)
	if cleanRoot != "" && !isDevRepositoryDir(cleanRoot) {
		return filepath.Join(cleanRoot, "logs")
	}
	if runtime.GOOS == "darwin" && strings.TrimSpace(homeDir) != "" {
		return filepath.Join(paths.CleanAbs(homeDir), "Library", "Application Support", "switchacc", "logs")
	}
	if defaultRoot := paths.InstallRootDir(); defaultRoot != "" {
		return filepath.Join(defaultRoot, "logs")
	}
	return filepath.Join(paths.CleanAbs(homeDir), "logs")
}

// AppendDiagnosticLogWithHome appends a diagnostic warning entry to the provision log.
func AppendDiagnosticLogWithHome(installRoot, homeDir, phase, output string, err error) {
	appendDiagnosticLogWithHome(installRoot, homeDir, phase, output, err)
}

func appendDiagnosticLogWithHome(installRoot, homeDir, phase, output string, err error) {
	logDir := resolveProvisionLogDir(installRoot, homeDir)
	logMu.Lock()
	defer logMu.Unlock()

	if mkErr := os.MkdirAll(logDir, 0o755); mkErr != nil {
		return
	}
	logPath := filepath.Join(logDir, "provision.log")
	if info, statErr := os.Stat(logPath); statErr == nil && info.Size() > 512*1024 {
		rotated := logPath + ".1"
		_ = os.Remove(rotated)
		_ = os.Rename(logPath, rotated)
	}

	phase = strings.TrimSpace(phase)
	if phase == "" {
		phase = "provision"
	}

	var buf bytes.Buffer
	ts := time.Now().Format(time.RFC3339)
	errText := "<nil>"
	if err != nil {
		errText = strings.TrimSpace(err.Error())
	}
	_, _ = fmt.Fprintf(&buf, "[%s] phase=%s status=partial_warning err=%s\n", ts, phase, errText)
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			buf.WriteString("  " + trimmed + "\n")
		}
	}

	f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if openErr != nil {
		return
	}
	_, _ = f.Write(buf.Bytes())
	_ = f.Close()
}

func siblingCeoKitBinary(exePath string) string {
	clean := paths.CleanAbs(exePath)
	if clean == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(clean), "ceo-kit.exe")
}

func selfHealWithExecutable(ctx context.Context, exePath string) {
	clean := paths.CleanAbs(exePath)
	if clean == "" || isDevRepositoryExecutable(clean) {
		return
	}
	ceoKit := siblingCeoKitBinary(clean)
	info, err := os.Stat(ceoKit)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	installRoot := deriveInstallRootFromBinary(ceoKit)
	if isDevRepositoryDir(installRoot) {
		return
	}
	var out bytes.Buffer
	err = InstallOrSync(ctx, Options{
		InstallRoot: installRoot,
		BinPath:     ceoKit,
		Out:         &out,
	})
	if err != nil {
		home, _ := os.UserHomeDir()
		appendDiagnosticLogWithHome(installRoot, home, "startup-self-heal", out.String(), err)
	}
}

// SelfHealAsync runs startup self-healing in a background goroutine unless disabled.
func SelfHealAsync(ctx context.Context) {
	if strings.TrimSpace(os.Getenv(envDisableSelfHeal)) != "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	selfHealWG.Add(1)
	go func() {
		defer selfHealWG.Done()
		exe, err := os.Executable()
		if err != nil {
			return
		}
		selfHealWithExecutable(ctx, exe)
	}()
}
