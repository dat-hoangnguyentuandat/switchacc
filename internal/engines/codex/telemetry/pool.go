package telemetry

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
)

type quotaRunState struct {
	mu           sync.Mutex
	lastHTTPDone time.Time
	cursor       string
	rateLimited  int
}

type task struct {
	email string
	index int
}

type TelemetryPool struct {
	client  QuotaClient
	cache   *QuotaCache
	store   store.AccountStore
	delay   time.Duration
	now     func() time.Time
	batch   quotaRunState
	singles sync.Map
}

func NewTelemetryPool(client QuotaClient, cache *QuotaCache, st store.AccountStore, delay time.Duration) *TelemetryPool {
	if delay <= 0 {
		delay = 350 * time.Millisecond
	}
	return &TelemetryPool{
		client: client,
		cache:  cache,
		store:  st,
		delay:  delay,
		now:    time.Now,
	}
}

func (p *TelemetryPool) Run(ctx context.Context, req RefreshRequest, onProgress func(RefreshProgress)) RefreshResult {
	if req.Source == RefreshSourceManualSingle {
		norm := strings.ToLower(strings.TrimSpace(req.Email))
		val, _ := p.singles.LoadOrStore(norm, &quotaRunState{})
		st := val.(*quotaRunState)
		st.mu.Lock()
		defer st.mu.Unlock()
		return p.run(ctx, req, st, onProgress)
	}
	p.batch.mu.Lock()
	defer p.batch.mu.Unlock()
	return p.run(ctx, req, &p.batch, onProgress)
}

func (p *TelemetryPool) run(ctx context.Context, req RefreshRequest, state *quotaRunState, onProgress func(RefreshProgress)) RefreshResult {
	started := p.now().UTC()
	res := RefreshResult{
		Request:   req,
		StartedAt: started,
	}

	var tasks []task
	if req.Source == RefreshSourceManualSingle {
		norm := strings.ToLower(strings.TrimSpace(req.Email))
		if norm == "" {
			res.Err = errors.New("empty email")
			res.CompletedAt = p.now().UTC()
			return res
		}
		tasks = append(tasks, task{email: norm, index: 0})
	} else {
		accounts, err := p.store.ListAccounts()
		if err != nil {
			res.Err = errors.New("account_list_failed")
			res.CompletedAt = p.now().UTC()
			return res
		}
		if p.cache != nil {
			p.cache.RemoveMissing(accounts)
		}
		for _, acc := range accounts {
			if acc == nil {
				continue
			}
			email := strings.ToLower(strings.TrimSpace(acc.Email))
			if email == "" {
				continue
			}
			if strings.EqualFold(acc.Status, "off") {
				res.Skipped++
				res.Accounts = append(res.Accounts, AccountResult{
					Email:   email,
					Outcome: "skipped",
					Reason:  "off",
				})
				continue
			}
			tasks = append(tasks, task{email: email, index: len(tasks)})
		}
	}

	res.Total = len(tasks)
	if len(tasks) == 0 {
		p.finish(&res)
		return res
	}

	var (
		mu          sync.Mutex
		rateLimited bool
		processed   int
		paceMu      sync.Mutex
	)

	waitPace := func() error {
		paceMu.Lock()
		defer paceMu.Unlock()
		if !state.lastHTTPDone.IsZero() && p.delay > 0 {
			wait := p.delay - p.now().Sub(state.lastHTTPDone)
			if wait > 0 {
				t := time.NewTimer(wait)
				defer t.Stop()
				select {
				case <-t.C:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
		return nil
	}

	workers := 2
	if len(tasks) < workers {
		workers = len(tasks)
	}
	taskCh := make(chan task, len(tasks))
	for _, t := range tasks {
		taskCh <- t
	}
	close(taskCh)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range taskCh {
				mu.Lock()
				rl := rateLimited
				mu.Unlock()
				if rl {
					mu.Lock()
					res.NotAttempted++
					ar := AccountResult{Email: t.email, Outcome: "not_attempted", Reason: "rate_limited"}
					processed++
					p.publishAccountResultLocked(&res, ar, processed, onProgress)
					mu.Unlock()
					continue
				}
				if err := waitPace(); err != nil {
					mu.Lock()
					res.Canceled++
					ar := AccountResult{Email: t.email, Outcome: "canceled", Reason: "canceled"}
					processed++
					p.publishAccountResultLocked(&res, ar, processed, onProgress)
					mu.Unlock()
					continue
				}

				ar, cooldownUntil := p.fetchSingleAccount(ctx, t.email)
				paceMu.Lock()
				state.lastHTTPDone = p.now()
				paceMu.Unlock()

				mu.Lock()
				if !cooldownUntil.IsZero() {
					rateLimited = true
					if cooldownUntil.After(res.CooldownUntil) {
						res.CooldownUntil = cooldownUntil
					}
				}
				switch ar.Outcome {
				case "success":
					res.Succeeded++
				case "skipped":
					res.Skipped++
				case "canceled":
					res.Canceled++
				default:
					res.Failed++
				}
				processed++
				p.publishAccountResultLocked(&res, ar, processed, onProgress)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if ctx.Err() != nil && res.Err == nil {
		res.Err = ctx.Err()
	}
	p.finish(&res)
	return res
}

func (p *TelemetryPool) publishAccountResultLocked(res *RefreshResult, ar AccountResult, processed int, onProgress func(RefreshProgress)) {
	res.Accounts = append(res.Accounts, ar)
	if onProgress != nil {
		onProgress(RefreshProgress{
			Request:   res.Request,
			Processed: processed,
			Total:     res.Total,
			Account:   ar,
		})
	}
}

func (p *TelemetryPool) fetchSingleAccount(ctx context.Context, email string) (AccountResult, time.Time) {
	var epoch uint64
	initialGeneration := ""
	if p.cache != nil {
		if p.cache.IsResetBusy(email) {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "reset_busy"}, time.Time{}
		}
		epoch = p.cache.ReadEpoch(email)
	}
	if p.store != nil {
		acc, err := p.store.GetAccount(email)
		if err != nil {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "account_unavailable"}, time.Time{}
		}
		initialGeneration = acc.Generation
		if initialGeneration == "" {
			initialGeneration = model.CredentialGeneration(acc.AuthData)
		}
		if strings.EqualFold(acc.Status, "off") {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "off"}, time.Time{}
		}
	}

	callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	data, err := p.client.FetchQuota(callCtx, email)
	if p.store != nil {
		current, getErr := p.store.GetAccount(email)
		if getErr != nil {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "account_unavailable"}, time.Time{}
		}
		generation := current.Generation
		if generation == "" {
			generation = model.CredentialGeneration(current.AuthData)
		}
		expected := initialGeneration
		if data != nil && data.Generation != "" {
			expected = data.Generation
		}
		if generation != expected {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "credential_changed"}, time.Time{}
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return AccountResult{Email: email, Outcome: "canceled", Reason: "canceled"}, time.Time{}
		}
		var (
			reason  string
			errMsg  string
			retryAt time.Time
		)
		var qe *QuotaError
		if errors.As(err, &qe) {
			reason = qe.Code
			errMsg = qe.Error()
			if qe.Code == "rate_limited" {
				retryAt = qe.RetryAt
			}
		} else if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
			errMsg = "timeout"
		} else {
			reason = "request_failed"
			errMsg = err.Error()
		}

		if p.cache != nil {
			if p.cache.IsResetBusy(email) {
				return AccountResult{Email: email, Outcome: "skipped", Reason: "reset_busy"}, time.Time{}
			}
			if p.cache.CurrentEpoch(email) > epoch {
				return AccountResult{Email: email, Outcome: "skipped", Reason: "superseded"}, time.Time{}
			}
			now := p.now().UTC()
			errData := &CodexQuotaData{
				Source:       SourceWhamUsageCurrent,
				Email:        email,
				RequestedAt:  now,
				FetchedAt:    now,
				ErrorCode:    reason,
				IsError:      true,
				ErrorMessage: errMsg,
			}
			if existing, ok := p.cache.Get(email); ok && existing != nil {
				errData.AccountID = existing.AccountID
				errData.Generation = existing.Generation
				errData.PlanType = existing.PlanType
				if existing.ResetCredits != nil {
					errData.ResetCredits = existing.ResetCredits.Clone()
				}
			}
			if !p.cache.CommitRead(email, epoch, errData) {
				if p.cache.IsResetBusy(email) {
					return AccountResult{Email: email, Outcome: "skipped", Reason: "reset_busy"}, time.Time{}
				}
				if p.cache.CurrentEpoch(email) > epoch {
					return AccountResult{Email: email, Outcome: "skipped", Reason: "superseded"}, time.Time{}
				}
			}
			return AccountResult{Email: email, Outcome: "failed", Reason: reason, Data: errData}, retryAt
		}
		return AccountResult{Email: email, Outcome: "failed", Reason: reason}, retryAt
	}

	if p.cache != nil {
		if p.cache.IsResetBusy(email) {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "reset_busy", Data: data}, time.Time{}
		}
		if p.cache.CurrentEpoch(email) > epoch {
			return AccountResult{Email: email, Outcome: "skipped", Reason: "superseded", Data: data}, time.Time{}
		}
		if !p.cache.CommitRead(email, epoch, data) {
			if p.cache.IsResetBusy(email) {
				return AccountResult{Email: email, Outcome: "skipped", Reason: "reset_busy", Data: data}, time.Time{}
			}
			if p.cache.CurrentEpoch(email) > epoch {
				return AccountResult{Email: email, Outcome: "skipped", Reason: "superseded", Data: data}, time.Time{}
			}
		}
	}
	return AccountResult{Email: email, Outcome: "success", Data: data}, time.Time{}
}

func (p *TelemetryPool) PollAccount(ctx context.Context, email string) (*CodexQuotaData, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return nil, errors.New("empty email")
	}
	callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	data, err := p.client.FetchQuota(callCtx, norm)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("timeout")
		}
		return nil, err
	}
	if p.cache != nil && data != nil {
		p.cache.Set(norm, data.Clone())
	}
	return data, nil
}

func (p *TelemetryPool) finish(res *RefreshResult) {
	res.CompletedAt = p.now().UTC()
	if p.cache != nil && p.cache.dir != "" {
		res.SaveErr = p.cache.SaveToDisk()
		res.PruneErr = p.cache.PruneDailyLogs(7)
	}
}
