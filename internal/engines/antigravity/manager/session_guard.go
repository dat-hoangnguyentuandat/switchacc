package manager

import (
	"context"
	"sync"
	"sync/atomic"
)

type sessionGuard struct {
	once       sync.Once
	gate       chan struct{}
	revision   atomic.Uint64
	pending    atomic.Int32
	cancelMu   sync.Mutex
	readCancel context.CancelFunc
}

func (g *sessionGuard) init() {
	g.once.Do(func() {
		g.gate = make(chan struct{}, 1)
	})
}

func (g *sessionGuard) lock(ctx context.Context) error {
	g.init()
	select {
	case g.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *sessionGuard) unlock() {
	select {
	case <-g.gate:
	default:
	}
}

func (g *sessionGuard) mutate(ctx context.Context, fn func(context.Context) error) error {
	g.pending.Add(1)
	defer g.pending.Add(-1)

	g.cancelMu.Lock()
	if g.readCancel != nil {
		g.readCancel()
	}
	g.cancelMu.Unlock()

	if err := g.lock(ctx); err != nil {
		return err
	}
	defer g.unlock()

	err := fn(ctx)
	g.revision.Add(1)
	return err
}

func (g *sessionGuard) read(ctx context.Context, fn func(context.Context, uint64) error) error {
	if err := g.lock(ctx); err != nil {
		return err
	}
	defer g.unlock()

	readCtx, cancel := context.WithCancel(ctx)
	g.cancelMu.Lock()
	g.readCancel = cancel
	g.cancelMu.Unlock()
	defer func() {
		g.cancelMu.Lock()
		g.readCancel = nil
		g.cancelMu.Unlock()
		cancel()
	}()

	rev := g.revision.Load()
	return fn(readCtx, rev)
}
