//go:build windows

package browser

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows/registry"
)

type WindowsLauncher struct {
	mu       sync.Mutex
	commands map[string][]string
}

func newPlatformLauncher() Launcher {
	return NewWindowsLauncher()
}

func NewWindowsLauncher() *WindowsLauncher {
	return &WindowsLauncher{
		commands: make(map[string][]string),
	}
}

func (w *WindowsLauncher) GetDefaultBrowser() (*BrowserInfo, error) {
	exe, args, err := w.resolveDefaultBrowserCommand()
	if err == nil && exe != "" {
		name := friendlyBrowserNameFromExe(exe)
		return &BrowserInfo{
			ID:        cleanBrowserID(name, exe),
			Name:      name,
			ExePath:   exe,
			IsDefault: true,
			Args:      args,
		}, nil
	}

	installed, listErr := w.ListInstalledBrowsers()
	if listErr != nil || len(installed) == 0 {
		return nil, ErrDefaultBrowserNotFound
	}
	for i := range installed {
		if installed[i].IsDefault {
			return &installed[i], nil
		}
	}
	return nil, ErrDefaultBrowserNotFound
}

func (w *WindowsLauncher) ListInstalledBrowsers() ([]BrowserInfo, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.commands == nil {
		w.commands = make(map[string][]string)
	}

	defExe, defArgs, defErr := w.resolveDefaultBrowserCommand()
	if defErr == nil && defExe != "" {
		w.commands[strings.ToLower(filepath.Clean(defExe))] = append([]string(nil), defArgs...)
	}

	type regRoot struct {
		root registry.Key
		path string
	}
	roots := []regRoot{
		{root: registry.LOCAL_MACHINE, path: `SOFTWARE\Clients\StartMenuInternet`},
		{root: registry.CURRENT_USER, path: `Software\Clients\StartMenuInternet`},
	}

	seen := make(map[string]struct{})
	var browsers []BrowserInfo

	for _, r := range roots {
		k, err := registry.OpenKey(r.root, r.path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		subKeys, err := k.ReadSubKeyNames(-1)
		_ = k.Close()
		if err != nil {
			continue
		}

		for _, sub := range subKeys {
			subPath := r.path + `\` + sub
			appKey, err := registry.OpenKey(r.root, subPath, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			displayName, _, _ := appKey.GetStringValue("")
			displayName = strings.TrimSpace(displayName)

			cmdKey, cmdErr := registry.OpenKey(appKey, `shell\open\command`, registry.QUERY_VALUE)
			_ = appKey.Close()
			if cmdErr != nil {
				continue
			}
			rawCmd, _, valErr := cmdKey.GetStringValue("")
			_ = cmdKey.Close()
			if valErr != nil {
				continue
			}

			rawCmd = strings.TrimSpace(rawCmd)
			exe, args, parseErr := ParseBrowserCommand(rawCmd)
			if parseErr != nil || !isRegularExecutable(exe) {
				continue
			}

			normKey := strings.ToLower(filepath.Clean(exe))
			w.commands[normKey] = append([]string(nil), args...)

			if _, exists := seen[normKey]; exists {
				continue
			}
			seen[normKey] = struct{}{}

			if displayName == "" {
				displayName = friendlyBrowserNameFromExe(exe)
			}

			isDef := defExe != "" && strings.EqualFold(exe, defExe)
			browsers = append(browsers, BrowserInfo{
				ID:        cleanBrowserID(displayName, exe),
				Name:      displayName,
				ExePath:   exe,
				IsDefault: isDef,
				Args:      args,
			})
		}
	}

	if defExe != "" && isRegularExecutable(defExe) {
		normDef := strings.ToLower(filepath.Clean(defExe))
		if _, exists := seen[normDef]; !exists {
			seen[normDef] = struct{}{}
			name := friendlyBrowserNameFromExe(defExe)
			browsers = append([]BrowserInfo{{
				ID:        cleanBrowserID(name, defExe),
				Name:      name,
				ExePath:   defExe,
				IsDefault: true,
				Args:      defArgs,
			}}, browsers...)
		}
	}

	if len(browsers) == 0 {
		return nil, ErrNoInstalledBrowsers
	}
	return browsers, nil
}

func (w *WindowsLauncher) Launch(exePath, targetURL string) error {
	url := strings.TrimSpace(targetURL)
	if url == "" {
		return errors.New("empty browser URL")
	}

	exe := strings.TrimSpace(exePath)
	if exe == "" {
		cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("system browser fallback launch: %w", err)
		}
		return nil
	}

	if !isRegularExecutable(exe) {
		return fmt.Errorf("browser executable not found or not a file: %s", exe)
	}

	w.mu.Lock()
	var cachedArgs []string
	if w.commands != nil {
		if a, ok := w.commands[strings.ToLower(filepath.Clean(exe))]; ok {
			cachedArgs = append([]string(nil), a...)
		}
	}
	w.mu.Unlock()

	args := append(cachedArgs, url)
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start browser (%s): %w", exe, err)
	}
	return nil
}

func (w *WindowsLauncher) resolveDefaultBrowserCommand() (string, []string, error) {
	ucKey, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return "", nil, err
	}
	progID, _, err := ucKey.GetStringValue("ProgId")
	_ = ucKey.Close()
	if err != nil {
		return "", nil, err
	}

	progID = strings.TrimSpace(progID)
	if progID == "" {
		return "", nil, errors.New("no UserChoice ProgId")
	}

	type cmdLoc struct {
		root registry.Key
		path string
	}
	locations := []cmdLoc{
		{root: registry.CURRENT_USER, path: `Software\Classes\` + progID + `\shell\open\command`},
		{root: registry.LOCAL_MACHINE, path: `SOFTWARE\Classes\` + progID + `\shell\open\command`},
		{root: registry.CLASSES_ROOT, path: progID + `\shell\open\command`},
	}

	for _, loc := range locations {
		k, openErr := registry.OpenKey(loc.root, loc.path, registry.QUERY_VALUE)
		if openErr != nil {
			continue
		}
		rawCmd, _, valErr := k.GetStringValue("")
		_ = k.Close()
		if valErr != nil {
			continue
		}
		rawCmd = strings.TrimSpace(rawCmd)
		exe, args, parseErr := ParseBrowserCommand(rawCmd)
		if parseErr != nil || !isRegularExecutable(exe) {
			continue
		}
		return filepath.Clean(exe), args, nil
	}

	return "", nil, fmt.Errorf("command not found for ProgId %s", progID)
}
