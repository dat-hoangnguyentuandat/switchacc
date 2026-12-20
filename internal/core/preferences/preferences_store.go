// Reconstructed from switchacc.exe (.text 0x140990ca0..0x140991be0 + RTTI 0x1420eee60)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package preferences

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const DefaultPreferencesPath = "logs/ui_preferences.json"

// UIPreferences stores local UI and automation settings.
type UIPreferences struct {
	AGPool          AccountPool `json:"ag_pool"`
	CodexPool       AccountPool `json:"codex_pool"`
	Theme           string      `json:"theme"`
	MaskAccounts    bool        `json:"mask_accounts"`
	AutoSwitch      *bool       `json:"auto_switch,omitempty"`
	CodexAutoSwitch *bool       `json:"codex_auto_switch,omitempty"`
	AlwaysOnTop     *bool       `json:"always_on_top,omitempty"`
	Language        string      `json:"language,omitempty"`
	DefaultTerminal string      `json:"default_terminal,omitempty"`
}

func (p *UIPreferences) GetDefaultTerminal() string {
	if p == nil || strings.TrimSpace(p.DefaultTerminal) == "" {
		return "PowerShell"
	}
	return strings.TrimSpace(p.DefaultTerminal)
}

func boolPtr(v bool) *bool {
	return &v
}

func defaultUIPreferences() *UIPreferences {
	return &UIPreferences{
		Theme:           "dark",
		AutoSwitch:      boolPtr(true),
		CodexAutoSwitch: boolPtr(true),
		AlwaysOnTop:     boolPtr(false),
		Language:        "vi",
		DefaultTerminal: "PowerShell",
	}
}

// IsAutoSwitchEnabled returns true if Antigravity auto-switch is enabled (default true).
func (p *UIPreferences) IsAutoSwitchEnabled() bool {
	if p == nil || p.AutoSwitch == nil {
		return true
	}
	return *p.AutoSwitch
}

// IsCodexAutoSwitchEnabled returns true if Codex auto-switch is enabled (default true).
func (p *UIPreferences) IsCodexAutoSwitchEnabled() bool {
	if p == nil || p.CodexAutoSwitch == nil {
		return true
	}
	return *p.CodexAutoSwitch
}

// LoadUIPreferences reads and normalizes UI preferences from path (defaulting to logs/ui_preferences.json).
func LoadUIPreferences(path string) (*UIPreferences, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultPreferencesPath
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultUIPreferences(), nil
		}
		return nil, fmt.Errorf("failed reading ui preferences: %w", err)
	}

	if strings.TrimSpace(string(raw)) == "" {
		return defaultUIPreferences(), nil
	}

	prefs := &UIPreferences{}
	if err := json.Unmarshal(raw, prefs); err != nil {
		return defaultUIPreferences(), nil
	}

	switch prefs.Theme {
	case "light", "warm", "dark":
	default:
		prefs.Theme = "dark"
	}
	if prefs.AutoSwitch == nil {
		prefs.AutoSwitch = boolPtr(true)
	}
	if prefs.CodexAutoSwitch == nil {
		prefs.CodexAutoSwitch = boolPtr(true)
	}
	if prefs.AlwaysOnTop == nil {
		prefs.AlwaysOnTop = boolPtr(true)
	}
	if prefs.Language != "en" && prefs.Language != "vi" {
		prefs.Language = "vi"
	}

	return prefs, nil
}

// SaveUIPreferences atomically writes UI preferences as indented JSON to path.
func SaveUIPreferences(path string, prefs *UIPreferences) error {
	if prefs == nil {
		prefs = defaultUIPreferences()
	}
	if strings.TrimSpace(path) == "" {
		path = DefaultPreferencesPath
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed creating directory for ui preferences %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".ui_preferences_tmp_*.json")
	if err != nil {
		return fmt.Errorf("failed creating temporary preferences file: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			if tmp != nil {
				_ = tmp.Close()
			}
			_ = os.Remove(tmpName)
		}
	}()

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(prefs); err != nil {
		return fmt.Errorf("failed encoding ui preferences: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("failed flushing temporary preferences file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed closing temporary preferences file: %w", err)
	}
	tmp = nil

	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(path)
		if err := os.Rename(tmpName, path); err != nil {
			return fmt.Errorf("failed replacing preferences file %s: %w", path, err)
		}
	}
	committed = true
	return nil
}
