//go:build windows

// Reconstructed from Uninstall.exe (.text 0x1401a8c80..0x1401a91c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package installstate

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	legacyCEOPluginUninstallKey    = `Software\Microsoft\Windows\CurrentVersion\Uninstall\ceo-plugin`
	legacyCEOPluginInstallStateKey = `Software\CEO Plugin\InstallState`
	legacyCEOPluginAppKey          = `Software\CEO Plugin`
)

// CleanupLegacyCEOPluginRegistryKeys removes legacy ceo-plugin registry keys under HKCU.
func CleanupLegacyCEOPluginRegistryKeys() error {
	return cleanupLegacyCEOPluginRegistryKeys(
		registry.CURRENT_USER,
		legacyCEOPluginUninstallKey,
		legacyCEOPluginInstallStateKey,
		legacyCEOPluginAppKey,
	)
}

func cleanupLegacyCEOPluginRegistryKeys(root registry.Key, key1, key2, key3 string) error {
	keys := [3]string{key1, key2, key3}
	var errs []error
	for _, k := range keys {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		err := registry.DeleteKey(root, trimmed)
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
