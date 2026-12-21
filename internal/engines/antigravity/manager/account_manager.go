package manager

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchacc/internal/engines/antigravity/clireloader"
	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/continuation"
	"switchacc/internal/engines/antigravity/model"
	"switchacc/internal/engines/antigravity/reloader"
	"switchacc/internal/engines/antigravity/scanner"
	"switchacc/internal/engines/antigravity/store"
	"switchacc/internal/engines/antigravity/wincred"
	"switchacc/internal/platform/browser"
	"switchacc/internal/platform/paths"
)

// AccountDisplayItem is the UI-ready summary of a single Antigravity account.
type AccountDisplayItem struct {
	Email        string             `json:"email"`
	Name         string             `json:"name,omitempty"`
	AvatarURL    string             `json:"avatar_url,omitempty"`
	ProfileDir   string             `json:"profile_dir,omitempty"`
	State        model.AccountState `json:"state"`
	Status       string             `json:"status"`
	IsActive     bool               `json:"is_active"`
	HasToken     bool               `json:"has_token"`
	DisplayBadge string             `json:"display_badge"`
	Tier         string             `json:"tier,omitempty"`
}

// AccountOverview is the aggregated view returned by SyncAndGetAccountStates.
type AccountOverview struct {
	Versioned             bool                  `json:"-"`
	Revision              uint64                `json:"revision"`
	IdentitySource        string                `json:"identity_source"`
	WarningCodes          []string              `json:"warning_codes,omitempty"`
	ActiveEmail           string                `json:"active_email"`
	NewlyCapturedEmails   []string              `json:"newly_captured_emails,omitempty"`
	Accounts              []AccountDisplayItem  `json:"accounts"`
	LanguageServerRunning bool                  `json:"language_server_running"`
	CLIRunning            bool                  `json:"cli_running,omitempty"`
	ServerInfo            *connector.ServerInfo `json:"server_info,omitempty"`
	Warnings              []string              `json:"warnings,omitempty"`
}

// CandidateAccountItem represents a Chrome-discovered candidate account available to add.
type CandidateAccountItem struct {
	Email      string
	HasToken   bool
	Added      bool
	FileExists bool
}

// SwitchOptions configures optional behavior for SwitchAccountWithOptions.
type SwitchOptions struct {
	SkipContinuation bool
	FallbackPrompt   string
	InterruptedHints []string
	TimelineDir      string
	IsFreeAccount    bool
}

// SwitchResult reports the full outcome of an account switch operation.
type SwitchResult struct {
	Success             bool                              `json:"success"`
	Message             string                            `json:"message"`
	TargetEmail         string                            `json:"target_email"`
	PreviousEmail       string                            `json:"previous_email"`
	Duration            time.Duration                     `json:"duration"`
	ActiveThreads       []continuation.ActiveThread       `json:"active_threads,omitempty"`
	HotSwapped          bool                              `json:"hot_swapped"`
	CredentialSwitched  bool                              `json:"credential_switched,omitempty"`
	ContinuationSummary *continuation.ContinuationSummary `json:"continuation_summary,omitempty"`
}

// AccountManager coordinates Antigravity account storage, live session discovery, OAuth login, and switching.
type AccountManager struct {
	session                  sessionGuard
	storedSnapshot           map[string]AccountDisplayItem
	discoveredSnapshot       map[string]bool
	mu                       sync.RWMutex
	store                    *store.AccountStore
	discoveredStore          *store.DiscoveredStore
	reloader                 *reloader.SessionReloader
	cliReloader              *clireloader.Reloader
	continuation             *continuation.Service
	cliContinuation          *continuation.Service
	chromeDir                string
	clientFinder             func(context.Context) (*connector.Client, error)
	desktopRunningFn         func(context.Context) bool
	userInfoFetcher          func(context.Context, string) (string, error)
	wincredReader            func() (*model.TokenData, error)
	wincredCandidatesReader  func() ([]wincred.TokenCandidate, error)
	wincredWriter            func(*model.TokenData) error
	wincredVerifier          func(*model.TokenData) error
	oauthRefresher           connector.OAuthRefresher
	hasCustomReloader        bool
	hasCustomWincredHandlers bool
	hasCustomOAuthHooks      bool
	resolvedTokenEmails      map[string]string
	resolvedTokenOrder       []string
	trackedAccounts          map[string]bool
	deletedOfflineEmails     map[string]bool
	oauthMu                  sync.Mutex
	activeOAuthSeq           uint64
	activeOAuthEmail         string
	activeOAuthCancel        context.CancelFunc
	chromeProfiles           map[string]string
	oauthSessionStarter      func(context.Context, string) (connector.OAuthPendingSession, error)
	browserOpener            func(string, string) error
}

func ensureCLIContinuationDefaults(svc *continuation.Service) *continuation.Service {
	if svc == nil {
		svc = continuation.NewService()
	}
	if svc.OutputDir == "" || svc.OutputDir == continuation.GetDefaultHistoryDir() {
		svc.OutputDir = filepath.Join(continuation.GetDefaultHistoryDir(), "cli")
	}
	cliDir := paths.AntigravityCLIDataDir()
	if strings.TrimSpace(svc.ConversationsDir) == "" && cliDir != "" {
		svc.ConversationsDir = filepath.Join(cliDir, "conversations")
	}
	if strings.TrimSpace(svc.SummariesDbPath) == "" && cliDir != "" {
		svc.SummariesDbPath = filepath.Join(cliDir, "conversation_summaries.db")
	}
	return svc
}

// NewAccountManager constructs an AccountManager wired to storeDir and default platform services.
func NewAccountManager(storeDir string) (*AccountManager, error) {
	accStore, err := store.NewAccountStore(storeDir)
	if err != nil {
		return nil, err
	}
	discStore, _ := store.NewDiscoveredStore(accStore.GetDiscoveredStoreDir())
	launcher := browser.NewLauncher()

	mgr := &AccountManager{
		storedSnapshot:          make(map[string]AccountDisplayItem),
		discoveredSnapshot:      make(map[string]bool),
		store:                   accStore,
		discoveredStore:         discStore,
		reloader:                reloader.NewSessionReloader(),
		cliReloader:             clireloader.NewReloader(),
		continuation:            continuation.NewService(),
		cliContinuation:         ensureCLIContinuationDefaults(nil),
		chromeDir:               scanner.GetDefaultChromeUserDataDir(),
		resolvedTokenEmails:     make(map[string]string),
		trackedAccounts:         make(map[string]bool),
		deletedOfflineEmails:    make(map[string]bool),
		chromeProfiles:          make(map[string]string),
		wincredReader:           wincred.ReadToken,
		wincredCandidatesReader: wincred.ReadTokenCandidates,
		wincredWriter:           wincred.WriteToken,
		wincredVerifier:         wincred.VerifyWrittenSlotConsistency,
		oauthRefresher:          connector.NewGoogleOAuthRefresher("", "", "", nil),
		userInfoFetcher:         connector.FetchGoogleUserInfoEmail,
		clientFinder: func(ctx context.Context) (*connector.Client, error) {
			info, derr := connector.DiscoverLanguageServerContext(ctx)
			if derr != nil {
				return nil, derr
			}
			return connector.NewClient(info), nil
		},
		oauthSessionStarter: func(ctx context.Context, expectedEmail string) (connector.OAuthPendingSession, error) {
			return connector.StartGoogleOAuthSession(ctx, connector.DefaultGoogleOAuthConfig(true), expectedEmail)
		},
		browserOpener: func(profileDir, rawURL string) error {
			return browser.LaunchChromeOrDefault(launcher, profileDir, rawURL)
		},
	}
	return mgr, nil
}

// Store returns the underlying AccountStore.
func (m *AccountManager) Store() *store.AccountStore {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.store
}

// ContinuationService returns the desktop continuation Service.
func (m *AccountManager) ContinuationService() *continuation.Service {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.continuation
}

// CLIContinuationService returns the CLI continuation Service.
func (m *AccountManager) CLIContinuationService() *continuation.Service {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cliContinuation
}

// HasRunningCLI reports whether an Antigravity CLI process is currently running.
func (m *AccountManager) HasRunningCLI() bool {
	if m == nil || m.cliReloader == nil {
		return false
	}
	return m.cliReloader.HasRunningCLI()
}

// ActiveCLIModelHint returns any active --model flag hint from running Antigravity CLI processes.
func (m *AccountManager) ActiveCLIModelHint() string {
	if m == nil || m.cliReloader == nil {
		return ""
	}
	return m.cliReloader.ActiveModelHint()
}
