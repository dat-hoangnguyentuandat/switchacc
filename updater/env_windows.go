// Reconstructed from switchacc.exe (.text 0x140b93280..0x140b93420)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

//go:build windows

package updater

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

func defaultRegistryLookup(subKey, valueName string) (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, subKey, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()

	val, _, err := k.GetStringValue(valueName)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(val), nil
}
