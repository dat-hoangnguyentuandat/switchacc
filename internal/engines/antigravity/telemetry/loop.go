package telemetry

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// AutoTelemetryLoop periodically polls TelemetryPool on a background goroutine.
type AutoTelemetryLoop struct {
	pool         *TelemetryPool
	interval     time.Duration
	isRefreshing atomic.Bool
	running      atomic.Bool
	triggerChan  chan struct{}
	stopChan     chan struct{}
	doneChan     chan struct{}
	stopOnce     sync.Once
	ctx          context.Context
	cancel       context.CancelFunc
	onUpdate     func([]*AccountQuotaData)
	onUpdateMu   sync.RWMutex
	mu           sync.Mutex
}

// NewAutoTelemetryLoop creates an AutoTelemetryLoop polling pool every interval.
func NewAutoTelemetryLoop(pool *TelemetryPool, interval time.Duration) *AutoTelemetryLoop {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	return &AutoTelemetryLoop{
		pool:        pool,
		interval:    interval,
		triggerChan: make(chan struct{}, 1),
		stopChan:    make(chan struct{}),
		doneChan:    make(chan struct{}),
	}
}

// SetUpdateCallback registers a callback invoked after each poll cycle completes.
func (l *AutoTelemetryLoop) SetUpdateCallback(cb func([]*AccountQuotaData)) {
	if l == nil {
		return
	}
	l.onUpdateMu.Lock()
	defer l.onUpdateMu.Unlock()
	l.onUpdate = cb
}

// Start begins the background polling loop.
func (l *AutoTelemetryLoop) Start(parentCtx context.Context) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running.Load() {
		return
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	l.ctx, l.cancel = context.WithCancel(parentCtx)
	l.stopChan = make(chan struct{})
	l.doneChan = make(chan struct{})
	l.stopOnce = sync.Once{}
	l.running.Store(true)
	go l.run()
}

func (l *AutoTelemetryLoop) run() {
	defer l.running.Store(false)
	defer close(l.doneChan)

	ticker := time.NewTicker(l.interval)
	defer ticker.Stop()

	l.poll()

	for {
		select {
		case <-l.ctx.Done():
			return
		case <-l.stopChan:
			return
		case <-l.triggerChan:
			l.poll()
		case <-ticker.C:
			l.poll()
		}
	}
}

func (l *AutoTelemetryLoop) poll() {
	if l == nil || l.pool == nil {
		return
	}
	if !l.isRefreshing.CompareAndSwap(false, true) {
		return
	}
	defer l.isRefreshing.Store(false)

	pollCtx, cancel := context.WithTimeout(l.ctx, 45*time.Second)
	defer cancel()

	results, err := l.pool.PollAll(pollCtx)
	if err != nil {
		return
	}
	l.onUpdateMu.RLock()
	cb := l.onUpdate
	l.onUpdateMu.RUnlock()
	if cb != nil {
		cb(results)
	}
}

// TriggerNow schedules an immediate out-of-band poll cycle.
func (l *AutoTelemetryLoop) TriggerNow() {
	if l == nil || !l.running.Load() {
		return
	}
	select {
	case l.triggerChan <- struct{}{}:
	default:
	}
}

// Stop halts the background polling loop and waits for it to exit.
func (l *AutoTelemetryLoop) Stop() {
	if l == nil {
		return
	}
	l.stopOnce.Do(func() {
		if l.cancel != nil {
			l.cancel()
		}
		select {
		case <-l.stopChan:
		default:
			close(l.stopChan)
		}
	})
	if l.running.Load() {
		<-l.doneChan
	}
}
