package lock

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	ErrAlreadyLocked = errors.New("lock is currently held by another process or goroutine")
	ErrEmptyName     = errors.New("lock name cannot be empty")
)

const defaultPollInterval = 50 * time.Millisecond

type Guard struct {
	Name       string
	Abandoned  bool
	once       sync.Once
	releaseFn  func() error
	releaseErr error
}

func (g *Guard) Release() error {
	if g == nil {
		return nil
	}
	g.once.Do(func() {
		if g.releaseFn != nil {
			g.releaseErr = g.releaseFn()
		}
	})
	return g.releaseErr
}

func TryAcquire(name string) (*Guard, bool, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, false, ErrEmptyName
	}
	return tryAcquirePlatform(trimmed)
}

func Acquire(ctx context.Context, name string, pollInterval time.Duration) (*Guard, bool, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, false, ErrEmptyName
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	return acquireWithOptionalWait(ctx, trimmed, pollInterval, true)
}

func IsLocked(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return false
	}
	return isLockedPlatform(trimmed)
}
