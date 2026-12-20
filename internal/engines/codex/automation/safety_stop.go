package automation

import (
	"sync"

	"switchacc/internal/core/preferences"
)

type PreferencesPersister func(enabled bool) error
type StatusNotifier func(event StatusEvent)

type SafetyStopManager struct {
	mu        sync.Mutex
	persister PreferencesPersister
	notifier  StatusNotifier
	onStop    func()
}

func DefaultPreferencesPersister(prefsPath string) PreferencesPersister {
	return func(enabled bool) error {
		prefs, err := preferences.LoadUIPreferences(prefsPath)
		if err != nil {
			prefs = &preferences.UIPreferences{}
		}
		val := enabled
		prefs.CodexAutoSwitch = &val
		return preferences.SaveUIPreferences(prefsPath, prefs)
	}
}

func NewSafetyStopManager(persister PreferencesPersister, notifier StatusNotifier, onStop func()) *SafetyStopManager {
	return &SafetyStopManager{
		persister: persister,
		notifier:  notifier,
		onStop:    onStop,
	}
}

func (m *SafetyStopManager) ExecuteSafetyStop(reason string) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.onStop != nil {
		m.onStop()
	}
	var persistErr error
	if m.persister != nil {
		persistErr = m.persister(false)
	}
	if m.notifier != nil {
		m.notifier(StatusEvent{
			Code:    StatusNoCandidate,
			Message: reason,
		})
	}
	return persistErr
}
