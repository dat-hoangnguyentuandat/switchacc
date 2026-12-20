package manager

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/store"
)

type SessionReloader interface {
	GetActiveSessionEmail() (string, error)
	Reconcile() error
}

type CodexCardView struct {
	Email     string             `json:"email"`
	PlanType  string             `json:"plan_type"`
	State     model.AccountState `json:"state"`
	Status    string             `json:"status"`
	CanDelete bool               `json:"can_delete"`
	CanToggle bool               `json:"can_toggle"`
	CreatedAt time.Time          `json:"created_at"`
}

type AccountManager interface {
	BootstrapActiveSession() error
	DeleteAccount(email string) error
	GetActiveEmail() (string, error)
	ListCards() ([]*CodexCardView, error)
	SwitchAccount(ctx context.Context, email string) (model.SwitchResult, error)
	SetDisabled(email string, disabled bool) error
}

type AccountManagerConfig struct {
	Store          store.AccountStore
	ActiveAuthPath string
	Reloader       SessionReloader
	Switcher       model.Switcher
	ActiveResolver func() (string, error)
	Gate           *model.Coordinator
}

type accountManager struct {
	store          store.AccountStore
	activeAuthPath string
	reloader       SessionReloader
	switcher       model.Switcher
	activeResolver func() (string, error)
	mu             sync.RWMutex
	gate           *model.Coordinator
}

func NewAccountManager(cfg AccountManagerConfig) (AccountManager, error) {
	if cfg.Switcher == nil {
		return nil, errors.New("missing Codex switch service")
	}
	if cfg.Store == nil {
		return nil, errors.New("missing account store in account manager config")
	}
	gate := cfg.Gate
	if gate == nil {
		gate = &model.Coordinator{}
	}
	return &accountManager{
		store:          cfg.Store,
		activeAuthPath: cfg.ActiveAuthPath,
		reloader:       cfg.Reloader,
		switcher:       cfg.Switcher,
		activeResolver: cfg.ActiveResolver,
		gate:           gate,
	}, nil
}

func (m *accountManager) BootstrapActiveSession() error {
	if m.reloader == nil {
		return nil
	}
	return m.reloader.Reconcile()
}

func (m *accountManager) resolveActiveEmail() (string, error) {
	if m.activeResolver != nil {
		return m.activeResolver()
	}
	if m.reloader != nil {
		return m.reloader.GetActiveSessionEmail()
	}
	return "", nil
}

func (m *accountManager) GetActiveEmail() (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.resolveActiveEmail()
}

func (m *accountManager) ListCards() ([]*CodexCardView, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	activeEmail, _ := m.resolveActiveEmail()
	normActive := strings.ToLower(strings.TrimSpace(activeEmail))

	accounts, err := m.store.ListAccounts()
	if err != nil {
		return nil, fmt.Errorf("list accounts from store: %w", err)
	}

	cards := make([]*CodexCardView, 0, len(accounts))
	for _, acc := range accounts {
		if acc == nil {
			continue
		}
		email := strings.ToLower(strings.TrimSpace(acc.Email))
		status := acc.Status
		if status == "" {
			status = "on"
		}
		plan := acc.PlanType
		if plan == "" {
			plan = "free"
		}
		isActive := normActive != "" && strings.EqualFold(email, normActive)
		state := model.AccountStateReady
		if isActive {
			state = model.AccountStateActive
		} else if strings.EqualFold(status, "off") {
			state = model.AccountStateDisabled
		}
		cards = append(cards, &CodexCardView{
			Email:     email,
			PlanType:  plan,
			State:     state,
			Status:    status,
			CanDelete: !isActive,
			CanToggle: !isActive,
			CreatedAt: acc.CreatedAt,
		})
	}

	sort.SliceStable(cards, func(i, j int) bool {
		if !cards[i].CreatedAt.Equal(cards[j].CreatedAt) {
			return cards[i].CreatedAt.Before(cards[j].CreatedAt)
		}
		return cards[i].Email < cards[j].Email
	})
	return cards, nil
}

func (m *accountManager) DeleteAccount(email string) error {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return store.ErrInvalidEmail
	}
	m.gate.Lock()
	defer m.gate.Unlock()
	if err := m.gate.Check(""); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if active, err := m.resolveActiveEmail(); err == nil && strings.EqualFold(strings.TrimSpace(active), norm) {
		return errors.New("cannot delete active account")
	}
	return m.store.DeleteAccount(norm)
}

func (m *accountManager) SetDisabled(email string, disabled bool) error {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return store.ErrInvalidEmail
	}
	m.gate.Lock()
	defer m.gate.Unlock()
	if err := m.gate.Check(""); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	acc, err := m.store.GetAccount(norm)
	if err != nil {
		return err
	}
	if strings.EqualFold(acc.Status, "off") == disabled {
		return nil
	}
	nextStatus := "off"
	if !disabled {
		toks, tErr := acc.GetTokens()
		if tErr != nil || !toks.IsValid() {
			return errors.New("cannot enable account with invalid tokens")
		}
		nextStatus = "on"
	}
	return m.store.SetAccountStatus(norm, nextStatus)
}

func (m *accountManager) SwitchAccount(ctx context.Context, email string) (model.SwitchResult, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return model.SwitchResult{}, store.ErrInvalidEmail
	}
	return m.switcher.Run(ctx, model.SwitchRequest{
		Source:          model.SwitchSourceManual,
		CandidateEmails: []string{norm},
	})
}
