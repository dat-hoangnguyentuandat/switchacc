package automation

import (
	"context"
	"errors"
	"strings"

	"switchacc/internal/platform/lock"
)

const defaultSwitchGateMutexName = "Local\\switchacc_Antigravity_SwitchGate"

var ErrSwitchGateBusy = errors.New("switch gate is busy")

// SwitchGate serializes account switches both in-process and across processes via a named Windows mutex.
type SwitchGate struct {
	mutexName string
	inProcSem chan struct{}
}

// GetDefaultSwitchGateName returns the default cross-process mutex name for Antigravity switches.
func GetDefaultSwitchGateName() string {
	return defaultSwitchGateMutexName
}

// NewSwitchGate constructs a SwitchGate using mutexName (or default if empty).
func NewSwitchGate(mutexName string) *SwitchGate {
	name := strings.TrimSpace(mutexName)
	if name == "" {
		name = GetDefaultSwitchGateName()
	}
	return &SwitchGate{
		mutexName: name,
		inProcSem: make(chan struct{}, 1),
	}
}

// TryExecute runs fn while holding both the in-process semaphore and cross-process mutex; returns ErrSwitchGateBusy if already locked.
func (g *SwitchGate) TryExecute(ctx context.Context, fn func(context.Context) error) error {
	if g == nil {
		return fn(ctx)
	}
	select {
	case g.inProcSem <- struct{}{}:
		defer func() { <-g.inProcSem }()
	default:
		return ErrSwitchGateBusy
	}

	guard, _, err := lock.TryAcquire(g.mutexName)
	if errors.Is(err, lock.ErrAlreadyLocked) {
		return ErrSwitchGateBusy
	}
	if err != nil {
		return err
	}
	if guard == nil {
		return ErrSwitchGateBusy
	}
	defer func() {
		if guard != nil {
			_ = guard.Release()
		}
	}()
	return fn(ctx)
}

// ExecuteSwitchWithGate executes fn under gate (creating a default SwitchGate if gate is nil).
func ExecuteSwitchWithGate(ctx context.Context, gate *SwitchGate, fn func(context.Context) error) error {
	if gate == nil {
		gate = NewSwitchGate("")
	}
	return gate.TryExecute(ctx, fn)
}
