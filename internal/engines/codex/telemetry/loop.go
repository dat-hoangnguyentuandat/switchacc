package telemetry

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

type RefreshTimer interface {
	Stop() bool
}

type RefreshClock interface {
	AfterFunc(d time.Duration, f func()) RefreshTimer
	Now() time.Time
}

type RefreshExecutor interface {
	Run(ctx context.Context, req RefreshRequest, onProgress func(RefreshProgress)) RefreshResult
}

type CoordinatorOptions struct {
	Interval   time.Duration
	Clock      RefreshClock
	OnStart    func(RefreshRequest)
	OnProgress func(RefreshProgress)
	OnComplete func(RefreshResult)
}

type wallClock struct{}

func (wallClock) Now() time.Time {
	return time.Now()
}

func (wallClock) AfterFunc(d time.Duration, f func()) RefreshTimer {
	return time.AfterFunc(d, f)
}

type RefreshCoordinator struct {
	pendingSingles map[string]bool
	mu             sync.Mutex
	executor       RefreshExecutor
	opts           CoordinatorOptions
	ctx            context.Context
	cancel         context.CancelFunc
	started        bool
	stopped        bool
	busy           bool
	singles        map[string]bool
	id             uint64
	epoch          uint64
	timer          RefreshTimer
	cooldown       time.Time
	wg             sync.WaitGroup
}

func NewRefreshCoordinator(executor RefreshExecutor, opts CoordinatorOptions) *RefreshCoordinator {
	if opts.Interval <= 0 {
		opts.Interval = 5 * time.Minute
	}
	if opts.Clock == nil {
		opts.Clock = wallClock{}
	}
	return &RefreshCoordinator{
		executor: executor,
		opts:     opts,
		singles:  make(map[string]bool),
	}
}

func (c *RefreshCoordinator) Start(parent context.Context) error {
	if parent == nil {
		return errors.New("nil quota parent context")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return errors.New("quota coordinator cannot restart")
	}
	if c.started {
		return nil
	}
	c.ctx, c.cancel = context.WithCancel(parent)
	c.started = true
	c.epoch++
	c.armLocked(c.opts.Interval, c.epoch)
	return nil
}

func (c *RefreshCoordinator) RequestBatch(source RefreshSource) RefreshReceipt {
	return c.request(source, "", 0)
}

func (c *RefreshCoordinator) RequestSingle(email string) RefreshReceipt {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return RefreshReceipt{Accepted: false, Reason: "invalid_request"}
	}
	return c.request(RefreshSourceManualSingle, norm, 0)
}

func (c *RefreshCoordinator) IsBusy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.busy || len(c.singles) > 0
}

func (c *RefreshCoordinator) CooldownUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cooldown
}

func (c *RefreshCoordinator) request(source RefreshSource, email string, expectedEpoch uint64) RefreshReceipt {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return RefreshReceipt{Accepted: false, Reason: "stopped"}
	}
	if !c.started {
		c.mu.Unlock()
		return RefreshReceipt{Accepted: false, Reason: "not_running"}
	}
	if expectedEpoch != 0 && expectedEpoch != c.epoch {
		c.mu.Unlock()
		return RefreshReceipt{Accepted: false, Reason: "obsolete_tick"}
	}
	now := c.opts.Clock.Now()
	if !c.cooldown.IsZero() && now.Before(c.cooldown) {
		retryAt := c.cooldown
		if source == RefreshSourceAuto {
			c.armLocked(retryAt.Sub(now), c.epoch)
		}
		c.mu.Unlock()
		return RefreshReceipt{Accepted: false, Reason: "cooldown", RetryAt: retryAt}
	}

	if source == RefreshSourceManualSingle {
		if c.busy || c.singles[email] {
			if c.pendingSingles == nil {
				c.pendingSingles = make(map[string]bool)
			}
			c.pendingSingles[email] = true
			c.mu.Unlock()
			return RefreshReceipt{Accepted: true, Reason: "queued"}
		}
		c.singles[email] = true
	} else {
		if c.busy {
			c.mu.Unlock()
			return RefreshReceipt{Accepted: false, Reason: "busy"}
		}
		c.busy = true
		if c.timer != nil {
			c.timer.Stop()
			c.timer = nil
		}
	}

	c.id++
	req := RefreshRequest{
		ID:     c.id,
		Source: source,
		Email:  email,
	}
	ctx := c.ctx
	c.wg.Add(1)
	c.mu.Unlock()

	if c.opts.OnStart != nil {
		c.opts.OnStart(req)
	}

	go func() {
		defer c.wg.Done()
		var res RefreshResult
		if c.executor != nil {
			res = c.executor.Run(ctx, req, c.opts.OnProgress)
		} else {
			res = RefreshResult{Request: req}
		}

		c.mu.Lock()
		var readySingles []string
		if req.Source == RefreshSourceManualSingle {
			delete(c.singles, req.Email)
		} else {
			c.busy = false
		}
		if !c.busy {
			for email := range c.pendingSingles {
				if !c.singles[email] {
					readySingles = append(readySingles, email)
					delete(c.pendingSingles, email)
				}
			}
		}
		if res.CooldownUntil.After(c.cooldown) {
			c.cooldown = res.CooldownUntil
		}
		if !c.stopped && req.Source != RefreshSourceManualSingle {
			delay := c.opts.Interval
			now := c.opts.Clock.Now()
			if c.cooldown.After(now) {
				if cd := c.cooldown.Sub(now); cd > delay {
					delay = cd
				}
			}
			c.epoch++
			c.armLocked(delay, c.epoch)
		}
		c.mu.Unlock()

		if c.opts.OnComplete != nil {
			c.opts.OnComplete(res)
		}
		for _, email := range readySingles {
			c.RequestSingle(email)
		}
	}()

	return RefreshReceipt{ID: req.ID, Accepted: true}
}

func (c *RefreshCoordinator) armLocked(delay time.Duration, epoch uint64) {
	if c.timer != nil {
		c.timer.Stop()
	}
	if delay <= 0 {
		delay = time.Second
	}
	c.timer = c.opts.Clock.AfterFunc(delay, func() {
		c.request(RefreshSourceAuto, "", epoch)
	})
}

func (c *RefreshCoordinator) Stop() {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.stopped = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	cancel := c.cancel
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
}
