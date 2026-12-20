package automation

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"switchacc/internal/platform/lock"
)

const switchGatePrefix = "Local\\switchacc_Codex_SwitchGate_"

type SwitchGate struct {
	mutexName string
	inProcSem chan struct{}
}

func GetDefaultSwitchGateName() string {
	user := strings.TrimSpace(os.Getenv("USERNAME"))
	if user == "" {
		user = strings.TrimSpace(os.Getenv("USER"))
	}
	if user == "" {
		user = strings.TrimSpace(os.Getenv("USERPROFILE"))
	}
	if user == "" {
		user = strings.TrimSpace(os.Getenv("HOME"))
	}
	if user == "" {
		user = "DefaultUser"
	}
	sum := sha256.Sum256([]byte(strings.ToLower(user)))
	return fmt.Sprintf("%s%s", switchGatePrefix, fmt.Sprintf("%x", sum[:8]))
}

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

func (g *SwitchGate) MutexName() string {
	if g == nil {
		return ""
	}
	return g.mutexName
}

func (g *SwitchGate) IsBusy() bool {
	if g == nil {
		return false
	}
	return len(g.inProcSem) > 0 || lock.IsLocked(g.mutexName)
}

func (g *SwitchGate) Execute(ctx context.Context, action func(abandoned bool) error) error {
	if action == nil {
		return errors.New("action cannot be nil")
	}
	select {
	case g.inProcSem <- struct{}{}:
		defer func() { <-g.inProcSem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	guard, abandoned, err := lock.Acquire(ctx, g.mutexName, 50*time.Millisecond)
	if err != nil {
		return err
	}
	defer func() {
		if guard != nil {
			_ = guard.Release()
		}
	}()
	return action(abandoned)
}

func (g *SwitchGate) TryExecute(action func(abandoned bool) error) (bool, error) {
	if action == nil {
		return false, errors.New("action cannot be nil")
	}
	select {
	case g.inProcSem <- struct{}{}:
		defer func() { <-g.inProcSem }()
	default:
		return false, nil
	}

	guard, abandoned, err := lock.TryAcquire(g.mutexName)
	if err != nil {
		return false, err
	}
	if guard == nil {
		return false, nil
	}
	defer func() {
		_ = guard.Release()
	}()
	return true, action(abandoned)
}
