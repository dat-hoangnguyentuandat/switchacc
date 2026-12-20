package glfallback

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type Action int

const (
	ActionContinue Action = iota
	ActionRelaunched
)

type Result struct {
	Action         Action
	SoftwareActive bool
	Renderer       string
}

const (
	envStep               = "TCS_SWGL_STEP"
	legacyEnvStep         = "AS_AUTO_SWITCHER_SWGL_STEP"
	stepActivate          = "activate"
	stepRecover           = "recover"
	envGalliumDriver      = "GALLIUM_DRIVER"
	galliumDriverLLVMpipe = "llvmpipe"

	openglDLLName    = "opengl32.dll"
	openglOldDLLName = "opengl32.dll.old"
	mesaSubDir       = "mesa"
	activeMarkerName = ".mesa_swgl_active"
)

var ErrFallbackInit = errors.New("software OpenGL fallback initialization failed")

type runtimeDeps struct {
	probeGL            func() (bool, string, error)
	adapterFingerprint func() string
	beforeReexec       func()
	reexec             func(exePath string, args []string, extraEnv map[string]string) error
	getenv             func(string) string
	setenv             func(string, string) error
	unsetenv           func(string) error
	args               []string
}

func EnsureCompatibleOpenGL(exePath string, beforeReexec func()) (Result, error) {
	return ensureCompatibleOpenGLPlatform(exePath, beforeReexec)
}

func evaluateAndApply(exePath string, deps runtimeDeps) (Result, error) {
	if deps.getenv == nil {
		deps.getenv = os.Getenv
	}
	if deps.setenv == nil {
		deps.setenv = os.Setenv
	}
	if deps.unsetenv == nil {
		deps.unsetenv = os.Unsetenv
	}

	dir := filepath.Dir(strings.TrimSpace(exePath))
	activeDLL := filepath.Join(dir, openglDLLName)
	oldDLL := filepath.Join(dir, openglOldDLLName)
	bundledMesaDLL := filepath.Join(dir, mesaSubDir, openglDLLName)
	markerPath := filepath.Join(dir, activeMarkerName)

	step := strings.TrimSpace(deps.getenv(envStep))
	if step == "" {
		step = strings.TrimSpace(deps.getenv(legacyEnvStep))
	}

	_ = os.Remove(oldDLL)

	activeInfo, activeErr := os.Stat(activeDLL)
	if activeErr != nil {
		var ok bool
		var renderer string
		if deps.probeGL != nil {
			ok, renderer, _ = deps.probeGL()
		}
		if ok {
			_ = os.Remove(markerPath)
			_ = deps.unsetenv(envStep)
			_ = deps.unsetenv(legacyEnvStep)
			return Result{Action: ActionContinue, SoftwareActive: false, Renderer: renderer}, nil
		}

		if step == stepActivate {
			return Result{}, fmt.Errorf("%w: step=%s", ErrFallbackInit, step)
		}

		if _, statErr := os.Stat(bundledMesaDLL); statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				_ = deps.unsetenv(envStep)
				_ = deps.unsetenv(legacyEnvStep)
				return Result{Action: ActionContinue, SoftwareActive: false, Renderer: renderer}, nil
			}
			return Result{}, fmt.Errorf("%w: stat bundled mesa dll: %v", ErrFallbackInit, statErr)
		}

		if err := stageFileAtomically(bundledMesaDLL, activeDLL); err != nil {
			return Result{}, fmt.Errorf("%w: stage mesa dll: %v", ErrFallbackInit, err)
		}

		var fp string
		if deps.adapterFingerprint != nil {
			fp = strings.TrimSpace(deps.adapterFingerprint())
		}
		if err := writeMarkerAtomically(markerPath, fp); err != nil {
			_ = os.Remove(activeDLL)
			return Result{}, fmt.Errorf("%w: write active marker: %v", ErrFallbackInit, err)
		}

		if deps.reexec == nil {
			return Result{}, fmt.Errorf("%w: missing reexec handler", ErrFallbackInit)
		}
		if deps.beforeReexec != nil {
			deps.beforeReexec()
		}
		extraEnv := map[string]string{
			envGalliumDriver: galliumDriverLLVMpipe,
			envStep:          stepActivate,
		}
		if err := deps.reexec(exePath, deps.args, extraEnv); err != nil {
			return Result{}, fmt.Errorf("%w: activate reexec: %v", ErrFallbackInit, err)
		}
		return Result{Action: ActionRelaunched, SoftwareActive: true, Renderer: renderer}, nil
	}

	// Software GL DLL is currently staged next to the executable.
	var currentFP string
	if deps.adapterFingerprint != nil {
		currentFP = strings.TrimSpace(deps.adapterFingerprint())
	}

	savedFPBytes, readErr := os.ReadFile(markerPath)
	savedFP := ""
	if readErr == nil {
		savedFP = strings.TrimSpace(string(savedFPBytes))
	}

	if step != stepRecover && currentFP != "" && savedFP != currentFP {
		_ = os.Remove(markerPath)
		if err := os.Rename(activeDLL, oldDLL); err != nil {
			_ = os.Remove(activeDLL)
		}
		if deps.reexec == nil {
			return Result{}, fmt.Errorf("%w: missing reexec handler", ErrFallbackInit)
		}
		if deps.beforeReexec != nil {
			deps.beforeReexec()
		}
		extraEnv := map[string]string{
			envStep: stepRecover,
		}
		if err := deps.reexec(exePath, deps.args, extraEnv); err != nil {
			return Result{}, fmt.Errorf("%w: recover reexec: %v", ErrFallbackInit, err)
		}
		return Result{Action: ActionRelaunched, SoftwareActive: false}, nil
	}

	if bundledInfo, err := os.Stat(bundledMesaDLL); err == nil && step != stepActivate {
		if activeInfo != nil && bundledInfo.Size() != activeInfo.Size() {
			_ = os.Remove(oldDLL)
			if renErr := os.Rename(activeDLL, oldDLL); renErr == nil {
				if stageErr := stageFileAtomically(bundledMesaDLL, activeDLL); stageErr == nil {
					if deps.reexec == nil {
						return Result{}, fmt.Errorf("%w: missing reexec handler", ErrFallbackInit)
					}
					if deps.beforeReexec != nil {
						deps.beforeReexec()
					}
					extraEnv := map[string]string{
						envGalliumDriver: galliumDriverLLVMpipe,
						envStep:          stepActivate,
					}
					if err := deps.reexec(exePath, deps.args, extraEnv); err != nil {
						return Result{}, fmt.Errorf("%w: upgrade reexec: %v", ErrFallbackInit, err)
					}
					return Result{Action: ActionRelaunched, SoftwareActive: true}, nil
				}
				_ = os.Rename(oldDLL, activeDLL)
			}
		}
	}

	_ = deps.setenv(envGalliumDriver, galliumDriverLLVMpipe)
	_ = deps.unsetenv(envStep)
	_ = deps.unsetenv(legacyEnvStep)
	return Result{Action: ActionContinue, SoftwareActive: true}, nil
}

func stageFileAtomically(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".opengl32_stage_*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	success = true
	return nil
}

func writeMarkerAtomically(markerPath, value string) error {
	tmp, err := os.CreateTemp(filepath.Dir(markerPath), ".mesa_marker_*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write([]byte(value + "\n")); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, markerPath); err != nil {
		return err
	}
	success = true
	return nil
}

func parseGLMajorMinor(version string) (int, int, bool) {
	trimmed := strings.TrimSpace(version)
	if trimmed == "" {
		return 0, 0, false
	}
	if sp := strings.IndexByte(trimmed, ' '); sp >= 0 {
		trimmed = trimmed[:sp]
	}
	dot := strings.IndexByte(trimmed, '.')
	if dot <= 0 || dot >= len(trimmed)-1 {
		return 0, 0, false
	}
	major, err := strconv.Atoi(trimmed[:dot])
	if err != nil {
		return 0, 0, false
	}
	minorStr := trimmed[dot+1:]
	for i := 0; i < len(minorStr); i++ {
		if minorStr[i] < '0' || minorStr[i] > '9' {
			minorStr = minorStr[:i]
			break
		}
	}
	if minorStr == "" {
		return 0, 0, false
	}
	minor, err := strconv.Atoi(minorStr)
	if err != nil {
		return 0, 0, false
	}
	return major, minor, true
}

func mergeEnvCaseInsensitive(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if !ok {
			out = append(out, entry)
			continue
		}
		overridden := false
		for okKey := range overrides {
			if strings.EqualFold(k, okKey) {
				overridden = true
				break
			}
		}
		if !overridden {
			out = append(out, entry)
		}
	}

	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+overrides[k])
	}
	return out
}
