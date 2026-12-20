// Reconstructed from switchacc.exe (.text 0x1401b4e60..0x1401b50c0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package i18n

import "sync"

const (
	LocaleVI = "vi"
	LocaleEN = "en"
)

var (
	localeMu      sync.RWMutex
	currentLocale = LocaleVI
)

// SetCurrentLocale updates the active UI locale ("en" or "vi"), defaulting to "vi".
func SetCurrentLocale(locale string) {
	localeMu.Lock()
	defer localeMu.Unlock()

	if locale != LocaleEN && locale != LocaleVI {
		locale = LocaleVI
	}
	currentLocale = locale
}

// GetCurrentLocale returns the active UI locale.
func GetCurrentLocale() string {
	localeMu.RLock()
	defer localeMu.RUnlock()

	return currentLocale
}
