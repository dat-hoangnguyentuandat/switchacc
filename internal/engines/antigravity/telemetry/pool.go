package telemetry

import (
	"context"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/store"
)

// AccountSource provides stored accounts and metadata persistence for TelemetryPool.
type AccountSource interface {
	ListAccounts() ([]AccountTokenInfo, error)
	GetAccountStatus(email string) (string, error)
	GetRefreshToken(email string) (string, error)
	GetTokenData(email string) (*model.TokenData, error)
	UpdateAccountTelemetryMetadata(email, tier, projectID string, isGcpTos *bool, updatedToken *model.TokenData) error
	GetAccountTosState(email string) (bool, string, string, error)
	SetAccountTosState(email, source, reason string) error
	ClearAccountTosState(email string) error
}

// StoreAccountSource adapts *store.AccountStore to AccountSource.
type StoreAccountSource struct {
	store *store.AccountStore
}

// NewStoreAccountSource wraps an *store.AccountStore as an AccountSource.
func NewStoreAccountSource(s *store.AccountStore) *StoreAccountSource {
	return &StoreAccountSource{store: s}
}

func (s *StoreAccountSource) ListAccounts() ([]AccountTokenInfo, error) {
	if s == nil || s.store == nil {
		return nil, nil
	}
	emails, err := s.store.ListAccounts()
	if err != nil {
		return nil, err
	}
	out := make([]AccountTokenInfo, 0, len(emails))
	for _, email := range emails {
		env, gerr := s.store.GetAccountEnvelope(email)
		if gerr != nil || env == nil {
			continue
		}
		info := AccountTokenInfo{
			Email:     email,
			Status:    env.Status,
			TokenData: env.TokenData,
		}
		if env.TokenData != nil {
			info.RefreshToken = env.TokenData.RefreshToken
		}
		out = append(out, info)
	}
	return out, nil
}

func (s *StoreAccountSource) GetAccountStatus(email string) (string, error) {
	if s == nil || s.store == nil {
		return store.AccountStatusOn, nil
	}
	return s.store.GetAccountStatus(email)
}

func (s *StoreAccountSource) GetRefreshToken(email string) (string, error) {
	if s == nil || s.store == nil {
		return "", nil
	}
	tok, err := s.store.GetAccount(email)
	if err != nil || tok == nil {
		return "", err
	}
	return tok.RefreshToken, nil
}

func (s *StoreAccountSource) GetTokenData(email string) (*model.TokenData, error) {
	if s == nil || s.store == nil {
		return nil, nil
	}
	return s.store.GetAccount(email)
}

func (s *StoreAccountSource) UpdateAccountTelemetryMetadata(email, tier, projectID string, isGcpTos *bool, updatedToken *model.TokenData) error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.UpdateAccountTelemetryMetadata(email, tier, projectID, isGcpTos, updatedToken)
}

func (s *StoreAccountSource) GetAccountTosState(email string) (bool, string, string, error) {
	if s == nil || s.store == nil {
		return false, "", "", nil
	}
	return s.store.GetAccountTosState(email)
}

func (s *StoreAccountSource) SetAccountTosState(email, source, reason string) error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.SetAccountTosState(email, source, reason)
}

func (s *StoreAccountSource) ClearAccountTosState(email string) error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.ClearAccountTosState(email)
}

// TelemetryPool coordinates concurrent quota polling across all stored Antigravity accounts.
type TelemetryPool struct {
	client            QuotaClientInterface
	cache             *QuotaCache
	source            AccountSource
	localQuotaFetcher func(context.Context, string) (*AccountQuotaData, error)
}

// NewTelemetryPool constructs a TelemetryPool.
func NewTelemetryPool(client QuotaClientInterface, cache *QuotaCache, source AccountSource) *TelemetryPool {
	return &TelemetryPool{
		client: client,
		cache:  cache,
		source: source,
	}
}

// Cache returns the underlying QuotaCache.
func (p *TelemetryPool) Cache() *QuotaCache {
	if p == nil {
		return nil
	}
	return p.cache
}

// SetLocalQuotaFetcher registers an optional fallback local quota fetcher.
func (p *TelemetryPool) SetLocalQuotaFetcher(fn func(context.Context, string) (*AccountQuotaData, error)) {
	if p != nil {
		p.localQuotaFetcher = fn
	}
}

// HydrateTosStateFromStore overlays persisted TOS-blocked state from the AccountSource onto data.
func (p *TelemetryPool) HydrateTosStateFromStore(email string, data *AccountQuotaData) {
	if p == nil || p.source == nil || data == nil {
		return
	}
	blocked, src, reason, err := p.source.GetAccountTosState(email)
	if err != nil || !blocked {
		return
	}
	if !data.TosBlocked {
		data.TosBlocked = true
		data.TosBlockSource = src
		data.TosReason = reason
		recomputeQuotaStatus(data)
	}
}

func isOAuthRequiredQuota(data *AccountQuotaData) bool {
	if data == nil {
		return false
	}
	if data.Status == QuotaStatusUnauthorized {
		return true
	}
	if data.QuotaError != nil && data.QuotaError.Code == 401 {
		return true
	}
	lower := strings.ToLower(data.ErrorMessage)
	return strings.Contains(lower, "invalid_grant") || strings.Contains(lower, "revoked")
}

func (p *TelemetryPool) reconcileTosState(email string, data *AccountQuotaData) {
	if p == nil || p.source == nil || data == nil {
		return
	}
	if data.TosBlocked {
		_ = p.source.SetAccountTosState(email, data.TosBlockSource, data.TosReason)
		return
	}
	if data.Status == QuotaStatusHealthy && len(data.RawBuckets) > 0 {
		_ = p.source.ClearAccountTosState(email)
	}
}

func (p *TelemetryPool) persistTelemetryMetadata(email string, data *AccountQuotaData, updatedToken *model.TokenData) {
	if p == nil || p.source == nil || data == nil {
		return
	}
	isGcp := data.IsGcpTos
	_ = p.source.UpdateAccountTelemetryMetadata(email, data.Tier, data.ProjectID, &isGcp, updatedToken)
}

func (p *TelemetryPool) pollAccountInfo(ctx context.Context, info AccountTokenInfo) *AccountQuotaData {
	email := strings.ToLower(strings.TrimSpace(info.Email))
	if strings.EqualFold(strings.TrimSpace(info.Status), store.AccountStatusOff) {
		data := &AccountQuotaData{
			Email:       email,
			Status:      QuotaStatusDisabled,
			LastUpdated: time.Now().UTC(),
		}
		if prev, ok := p.cache.Get(email); ok {
			data = PreserveFailedQuotaSummary(prev, data)
			data.Status = QuotaStatusDisabled
		}
		p.cache.Update(data)
		return data
	}

	var data *AccountQuotaData
	var updatedToken *model.TokenData
	var err error
	if info.TokenData != nil && info.TokenData.IsValid() {
		data, updatedToken, err = p.client.RetrieveUserQuotaWithToken(ctx, email, info.TokenData)
	} else {
		data, err = p.client.RetrieveUserQuota(ctx, email, info.RefreshToken)
	}

	if err != nil && data == nil {
		data = &AccountQuotaData{
			Email:        email,
			Status:       QuotaStatusError,
			ErrorMessage: err.Error(),
			LastUpdated:  time.Now().UTC(),
		}
	}
	if data != nil {
		if prev, ok := p.cache.Get(email); ok && (data.QuotaSummaryStale || err != nil) && !isOAuthRequiredQuota(data) {
			data = PreserveFailedQuotaSummary(prev, data)
		}
		p.HydrateTosStateFromStore(email, data)
		p.reconcileTosState(email, data)
		p.persistTelemetryMetadata(email, data, updatedToken)
		p.cache.Update(data)
	}
	return data
}

// PollAccount polls a single account by email and updates the cache.
func (p *TelemetryPool) PollAccount(ctx context.Context, email string) (*AccountQuotaData, error) {
	if p == nil || p.source == nil {
		return nil, nil
	}
	email = strings.ToLower(strings.TrimSpace(email))
	status, _ := p.source.GetAccountStatus(email)
	tok, err := p.source.GetTokenData(email)
	if err != nil && tok == nil {
		rt, rerr := p.source.GetRefreshToken(email)
		if rerr != nil {
			return nil, rerr
		}
		return p.pollAccountInfo(ctx, AccountTokenInfo{Email: email, RefreshToken: rt, Status: status}), nil
	}
	info := AccountTokenInfo{
		Email:     email,
		Status:    status,
		TokenData: tok,
	}
	if tok != nil {
		info.RefreshToken = tok.RefreshToken
	}
	return p.pollAccountInfo(ctx, info), nil
}

// PollActiveToken polls quota directly using a live TokenData (without requiring a stored account).
func (p *TelemetryPool) PollActiveToken(ctx context.Context, email string, token *model.TokenData) (*AccountQuotaData, error) {
	if p == nil || p.client == nil || token == nil {
		return nil, nil
	}
	data, _, err := p.client.RetrieveUserQuotaWithToken(ctx, email, token)
	if data != nil && p.cache != nil {
		p.cache.Update(data)
	}
	return data, err
}

// PollAll concurrently polls all accounts from AccountSource and persists the updated cache snapshot.
func (p *TelemetryPool) PollAll(ctx context.Context) ([]*AccountQuotaData, error) {
	if p == nil || p.source == nil {
		return nil, nil
	}
	accounts, err := p.source.ListAccounts()
	if err != nil {
		return nil, err
	}
	results := make([]*AccountQuotaData, len(accounts))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, acc := range accounts {
		wg.Add(1)
		go func(idx int, info AccountTokenInfo) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			results[idx] = p.pollAccountInfo(ctx, info)
		}(i, acc)
	}
	wg.Wait()

	if p.cache != nil {
		_ = p.cache.SaveToDisk()
	}

	filtered := make([]*AccountQuotaData, 0, len(results))
	for _, r := range results {
		if r != nil {
			filtered = append(filtered, r)
		}
	}
	return filtered, nil
}
