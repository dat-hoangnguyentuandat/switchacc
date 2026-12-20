package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
)

type ResetOutcome struct {
	Code           string
	Uncertain      bool
	QuotaUpdated   bool
	CreditsUpdated bool
	Err            error
	Data           *CodexQuotaData
}

type ResetPreparation struct {
	Email   string
	Credits *ResetCreditsData
	Credit  ResetCredit
	Epoch   uint64
	claimed atomic.Bool
}

type resetAccountState struct {
	mu       sync.Mutex
	cooldown time.Time
}

type resetRecord struct {
	Email      string    `json:"email"`
	AccountID  string    `json:"account_id"`
	Generation string    `json:"generation"`
	CreditID   string    `json:"credit_id"`
	RequestID  string    `json:"request_id"`
	CreatedAt  time.Time `json:"created_at"`
	State      string    `json:"state"`
}

type ResetService struct {
	client        AccountQuotaClient
	store         store.AccountStore
	cache         *QuotaCache
	dir           string
	accounts      sync.Map
	now           func() time.Time
	CooldownUntil func() time.Time
}

func NewResetService(client AccountQuotaClient, st store.AccountStore, cache *QuotaCache, dir string) *ResetService {
	return &ResetService{
		client: client,
		store:  st,
		cache:  cache,
		dir:    dir,
		now:    time.Now,
	}
}

func (s *ResetService) account(email string) *resetAccountState {
	key := strings.ToLower(strings.TrimSpace(email))
	val, _ := s.accounts.LoadOrStore(key, &resetAccountState{})
	return val.(*resetAccountState)
}

func (s *ResetService) cooldown(st *resetAccountState, err error) {
	var qe *QuotaError
	if errors.As(err, &qe) && !qe.RetryAt.IsZero() && qe.RetryAt.After(st.cooldown) {
		st.cooldown = qe.RetryAt
	}
}

func (s *ResetService) syncCooldown(st *resetAccountState) {
	if s.CooldownUntil != nil {
		if cd := s.CooldownUntil(); cd.After(st.cooldown) {
			st.cooldown = cd
		}
	}
}

func (s *ResetService) identityMatches(email, accountID, generation string) bool {
	if s.store == nil {
		return false
	}
	acc, err := s.store.GetAccount(email)
	if err != nil || strings.EqualFold(acc.Status, "off") {
		return false
	}
	toks, err := acc.GetTokens()
	if err != nil || !toks.IsValid() {
		return false
	}
	if accountID != "" && toks.AccountID != accountID {
		return false
	}
	gen := acc.Generation
	if gen == "" {
		gen = model.CredentialGeneration(acc.AuthData)
	}
	if generation != "" && gen != generation {
		return false
	}
	return true
}

func (s *ResetService) FetchQuota(ctx context.Context, email string) (*CodexQuotaData, error) {
	st := s.account(email)
	st.mu.Lock()
	defer st.mu.Unlock()
	return s.fetch(ctx, email, st)
}

func (s *ResetService) fetch(ctx context.Context, email string, st *resetAccountState) (*CodexQuotaData, error) {
	s.syncCooldown(st)
	if !st.cooldown.IsZero() && s.now().UTC().Before(st.cooldown) {
		return nil, &QuotaError{Code: "rate_limited", RetryAt: st.cooldown}
	}
	data, err := s.client.FetchQuota(ctx, email)
	if err != nil {
		s.cooldown(st, err)
		return nil, err
	}
	if credits, cErr := s.client.FetchResetCredits(ctx, email); cErr == nil && credits != nil {
		s.reconcileRecord(email, credits)
		data.ResetCredits = credits
	}
	return data, nil
}

func (s *ResetService) RefreshCredits(ctx context.Context, email string) (*ResetCreditsData, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	epoch := s.cache.ReadEpoch(norm)
	st := s.account(norm)
	st.mu.Lock()
	defer st.mu.Unlock()

	s.syncCooldown(st)
	if !st.cooldown.IsZero() && s.now().UTC().Before(st.cooldown) {
		return nil, &QuotaError{Code: "rate_limited", RetryAt: st.cooldown}
	}
	credits, err := s.client.FetchResetCredits(ctx, norm)
	if err != nil {
		s.cooldown(st, err)
		return nil, err
	}
	if !s.identityMatches(norm, credits.AccountID, credits.Generation) {
		return nil, &QuotaError{Code: "account_changed"}
	}
	s.reconcileRecord(norm, credits)
	s.cache.MergeResetCredits(norm, epoch, credits)
	return credits, nil
}

func (s *ResetService) Prepare(ctx context.Context, email string) (*ResetPreparation, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return nil, &QuotaError{Code: "invalid_account"}
	}
	epoch, ok := s.cache.ReserveReset(norm)
	if !ok {
		return nil, &QuotaError{Code: "reset_busy"}
	}

	st := s.account(norm)
	st.mu.Lock()
	defer st.mu.Unlock()

	s.syncCooldown(st)
	if !st.cooldown.IsZero() && s.now().UTC().Before(st.cooldown) {
		s.cache.ReleaseReset(norm, epoch)
		return nil, &QuotaError{Code: "rate_limited", RetryAt: st.cooldown}
	}

	credits, err := s.client.FetchResetCredits(ctx, norm)
	if err != nil {
		s.cooldown(st, err)
		s.cache.ReleaseReset(norm, epoch)
		return nil, err
	}
	s.reconcileRecord(norm, credits)
	if credits.Pending {
		s.cache.ReleaseReset(norm, epoch)
		return nil, &QuotaError{Code: "reset_pending"}
	}
	sel, ok := credits.Selected(s.now().UTC())
	if !ok {
		s.cache.ReleaseReset(norm, epoch)
		return nil, &QuotaError{Code: "credits_unavailable"}
	}
	return &ResetPreparation{
		Email:   norm,
		Credits: credits.Clone(),
		Credit:  sel,
		Epoch:   epoch,
	}, nil
}

func (s *ResetService) Cancel(prep *ResetPreparation) {
	if prep == nil {
		return
	}
	s.cache.ReleaseReset(prep.Email, prep.Epoch)
}

func (s *ResetService) Execute(ctx context.Context, prep *ResetPreparation) ResetOutcome {
	if prep == nil || !prep.claimed.CompareAndSwap(false, true) {
		return ResetOutcome{Code: "reset_busy", Err: &QuotaError{Code: "reset_busy"}}
	}
	defer s.cache.ReleaseReset(prep.Email, prep.Epoch)

	st := s.account(prep.Email)
	st.mu.Lock()
	defer st.mu.Unlock()

	s.syncCooldown(st)
	if !st.cooldown.IsZero() && s.now().UTC().Before(st.cooldown) {
		return ResetOutcome{Code: "rate_limited", Err: &QuotaError{Code: "rate_limited", RetryAt: st.cooldown}}
	}
	if s.cache.CurrentEpoch(prep.Email) != prep.Epoch {
		return ResetOutcome{Code: "account_changed", Err: &QuotaError{Code: "account_changed"}}
	}
	if !s.identityMatches(prep.Email, prep.Credits.AccountID, prep.Credits.Generation) {
		return ResetOutcome{Code: "account_changed", Err: &QuotaError{Code: "account_changed"}}
	}
	if !prep.Credits.Fresh(s.now().UTC()) {
		return ResetOutcome{Code: "confirmation_expired", Err: &QuotaError{Code: "confirmation_expired"}}
	}

	reqID := uuid.NewString()
	rec := resetRecord{
		Email:      prep.Email,
		AccountID:  prep.Credits.AccountID,
		Generation: prep.Credits.Generation,
		CreditID:   prep.Credit.ID,
		RequestID:  reqID,
		CreatedAt:  s.now().UTC(),
		State:      "pending",
	}
	if err := s.saveRecord(rec); err != nil {
		return ResetOutcome{Code: "reset_record_failed", Err: err}
	}

	res, err := s.client.ConsumeResetCredit(ctx, prep.Email, prep.Credits, prep.Credit.ID, reqID)
	if err != nil {
		s.cooldown(st, err)
		code := "reset_failed"
		var qe *QuotaError
		if errors.As(err, &qe) {
			code = qe.Code
		}
		return ResetOutcome{Code: code, Uncertain: res.Uncertain, Err: err}
	}

	rec.State = "resolved"
	_ = s.saveRecord(rec)

	// Refresh quota after reset
	data, fErr := s.fetch(ctx, prep.Email, st)
	if fErr != nil {
		return ResetOutcome{
			Code:      "reset_refresh_pending",
			Uncertain: false,
			Err:       fErr,
		}
	}
	s.publish(prep.Email, prep.Epoch, data)
	if s.cache != nil && s.cache.dir != "" {
		_ = s.cache.SaveToDisk()
	}
	return ResetOutcome{
		Code:           res.Code,
		QuotaUpdated:   true,
		CreditsUpdated: data.ResetCredits != nil,
		Data:           data,
	}
}

func (s *ResetService) publish(email string, epoch uint64, data *CodexQuotaData) {
	if s.cache != nil && data != nil {
		s.cache.CommitRead(email, epoch, data.Clone())
	}
}

func (s *ResetService) recordPath(email string) string {
	norm := strings.ToLower(strings.TrimSpace(email))
	sum := sha256.Sum256([]byte(norm))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:])+".json")
}

func (s *ResetService) loadRecord(email string) (resetRecord, bool, error) {
	if strings.TrimSpace(s.dir) == "" {
		return resetRecord{}, false, nil
	}
	p := s.recordPath(email)
	info, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return resetRecord{}, false, nil
		}
		return resetRecord{}, false, errors.New("reset_record_read")
	}
	if !info.Mode().IsRegular() {
		return resetRecord{}, false, errors.New("reset_record_invalid")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return resetRecord{}, false, errors.New("reset_record_read")
	}
	var rec resetRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return resetRecord{}, false, errors.New("reset_record_invalid")
	}
	return rec, true, nil
}

func (s *ResetService) saveRecord(rec resetRecord) error {
	if strings.TrimSpace(s.dir) == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := quotaDirectory(s.dir); err != nil {
		return err
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".reset-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceQuotaFile(tmpName, s.recordPath(rec.Email))
}

func (s *ResetService) reconcileRecord(email string, credits *ResetCreditsData) {
	if credits == nil {
		return
	}
	rec, ok, err := s.loadRecord(email)
	if err != nil || !ok || rec.State != "pending" {
		return
	}
	stillPresent := false
	for _, c := range credits.Credits {
		if c.ID == rec.CreditID && strings.EqualFold(c.Status, "available") {
			stillPresent = true
			break
		}
	}
	if !stillPresent {
		rec.State = "resolved"
		_ = s.saveRecord(rec)
	} else {
		credits.Pending = true
	}
}
