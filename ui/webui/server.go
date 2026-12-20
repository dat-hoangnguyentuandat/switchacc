package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"switchacc/internal/company/software_room/provision"
	"switchacc/internal/core/preferences"
	"switchacc/internal/core/storage"
	"switchacc/internal/core/version"
	agauto "switchacc/internal/engines/antigravity/automation"
	agconn "switchacc/internal/engines/antigravity/connector"
	agmgr "switchacc/internal/engines/antigravity/manager"
	agmodel "switchacc/internal/engines/antigravity/model"
	agstore "switchacc/internal/engines/antigravity/store"
	agtel "switchacc/internal/engines/antigravity/telemetry"
	cxauto "switchacc/internal/engines/codex/automation"
	cxbroker "switchacc/internal/engines/codex/broker"
	cxconn "switchacc/internal/engines/codex/connector"
	cxcont "switchacc/internal/engines/codex/continuation"
	cxipc "switchacc/internal/engines/codex/ipc"
	cxmgr "switchacc/internal/engines/codex/manager"
	cxmodel "switchacc/internal/engines/codex/model"
	cxrel "switchacc/internal/engines/codex/reloader"
	cxstore "switchacc/internal/engines/codex/store"
	cxswitch "switchacc/internal/engines/codex/switching"
	cxtel "switchacc/internal/engines/codex/telemetry"
	"switchacc/internal/platform/browser"
	"switchacc/internal/platform/paths"
	"switchacc/internal/platform/proc"
	"switchacc/updater"
)

type codexIPCRuntimeAdapter struct {
	client *cxipc.Client
}

func (a codexIPCRuntimeAdapter) ResetConnection() error {
	if a.client != nil {
		a.client.ResetConnection()
	}
	return nil
}

// DTOs mirrored in frontend/src/api.ts

type QuotaBucketDTO struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Percentage *float64 `json:"percentage"`
	ResetText  string   `json:"resetText"`
}

type AntigravityAccountDTO struct {
	ID             string         `json:"id"`
	Email          string         `json:"email"`
	Tier           string         `json:"tier"`
	IsCurrent      bool           `json:"isCurrent"`
	Disabled       bool           `json:"disabled"`
	LastUpdated    string         `json:"lastUpdated"`
	LastSwitchedAt string         `json:"lastSwitchedAt"`
	Tags           []string       `json:"tags"`
	Note           string         `json:"note"`
	ProjectID      string         `json:"projectId"`
	Error          string         `json:"error"`
	WarningKind    string         `json:"warningKind,omitempty"`
	WarningTitle   string         `json:"warningTitle,omitempty"`
	WarningDetail  string         `json:"warningDetail,omitempty"`
	ValidationURL  string         `json:"validationUrl,omitempty"`
	IsForbidden    bool           `json:"isForbidden,omitempty"`
	IsGcpTos       bool           `json:"isGcpTos,omitempty"`
	QuotaStale     bool           `json:"quotaStale,omitempty"`
	Gemini5h       QuotaBucketDTO `json:"gemini5h"`
	GeminiWeekly   QuotaBucketDTO `json:"geminiWeekly"`
	Claude5h       QuotaBucketDTO `json:"claude5h"`
	ClaudeWeekly   QuotaBucketDTO `json:"claudeWeekly"`
	Credits        string         `json:"credits"`
}

type CodexAccountDTO struct {
	ID             string         `json:"id"`
	Email          string         `json:"email"`
	Plan           string         `json:"plan"`
	IsCurrent      bool           `json:"isCurrent"`
	Disabled       bool           `json:"disabled"`
	LastUpdated    string         `json:"lastUpdated"`
	LastSwitchedAt string         `json:"lastSwitchedAt"`
	Tags           []string       `json:"tags"`
	Note           string         `json:"note"`
	Error          string         `json:"error"`
	Quota5h        QuotaBucketDTO `json:"quota5h"`
	QuotaWeekly    QuotaBucketDTO `json:"quotaWeekly"`
	AuthMode       string         `json:"authMode"`
}

type PreferencesDTO struct {
	AGPool          preferences.AccountPool `json:"agPool"`
	CodexPool       preferences.AccountPool `json:"codexPool"`
	Theme           string                  `json:"theme"`
	Language        string                  `json:"language"`
	MaskEmails      bool                    `json:"maskEmails"`
	AlwaysOnTop     bool                    `json:"alwaysOnTop"`
	AGAutoSwitch    bool                    `json:"agAutoSwitch"`
	CodexAutoSwitch bool                    `json:"codexAutoSwitch"`
	DefaultTerminal string                  `json:"defaultTerminal"`
}

type SoftwareRoomItemDTO struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Summary  string `json:"summary"`
	Content  string `json:"content"`
}

type AppStateDTO struct {
	Version            string                  `json:"version"`
	GitCommit          string                  `json:"gitCommit"`
	AGStoreDir         string                  `json:"agStoreDir"`
	CodexStoreDir      string                  `json:"codexStoreDir"`
	LocalEndpoint      string                  `json:"localEndpoint"`
	AGServerPort       int                     `json:"agServerPort"`
	AGRecycleCount     int                     `json:"agRecycleCount"`
	CodexRecycleCount  int                     `json:"codexRecycleCount"`
	AGSwitchCount      int                     `json:"agSwitchCount"`
	CodexSwitchCount   int                     `json:"codexSwitchCount"`
	IDEOnline          bool                    `json:"ideOnline"`
	CLIOnline          bool                    `json:"cliOnline"`
	CodexDesktopOnline bool                    `json:"codexDesktopOnline"`
	CodexCLIOnline     bool                    `json:"codexCliOnline"`
	AvailableTerminals []string                `json:"availableTerminals"`
	Preferences        PreferencesDTO          `json:"preferences"`
	Antigravity        []AntigravityAccountDTO `json:"antigravity"`
	Codex              []CodexAccountDTO       `json:"codex"`
}

type OAuthStatusDTO struct {
	Platform  string `json:"platform"`
	Status    string `json:"status"` // idle | pending | success | error
	Email     string `json:"email,omitempty"`
	Message   string `json:"message,omitempty"`
	AuthURL   string `json:"authUrl,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type Backend struct {
	mu          sync.RWMutex
	ctx         context.Context
	cancel      context.CancelFunc
	prefsPath   string
	prefs       *preferences.UIPreferences
	onAlwaysTop func(bool)
	oauthStatus map[string]OAuthStatusDTO

	agStoreDir   string
	agMgr        *agmgr.AccountManager
	agCache      *agtel.QuotaCache
	agPool       *agtel.TelemetryPool
	agLoop       *agtel.AutoTelemetryLoop
	agAutoCtrl   *agauto.AutomationController
	agSwitchGate *agauto.SwitchGate
	agOverview   *agmgr.AccountOverview

	cxStoreDir  string
	cxStore     cxstore.AccountStore
	cxMgr       cxmgr.AccountManager
	cxOAuth     cxmgr.OAuthManager
	cxSwitchSvc *cxswitch.Service
	cxBroker    *cxbroker.Client
	cxIPC       *cxipc.Client
	cxDesktop   *cxrel.WindowsChatGPTLifecycle
	cxCache     *cxtel.QuotaCache
	cxPool      *cxtel.TelemetryPool
	cxCoord     *cxtel.RefreshCoordinator
	cxResetSvc  *cxtel.ResetService
	cxAutoCtrl  *cxauto.AutomationController
	cxCards     []*cxmgr.CodexCardView
	cxDesktopOn bool
	cxCLIOn     bool

	updaterSvc *updater.Service
	updState   *appUpdaterState
	meta       *metaStore
	extra      *extraStore
	desktopCfg *desktopSettingsStore
	suite      *suiteStore
	listener   net.Listener
	httpServer *http.Server
}

func NewBackend() *Backend {
	ctx, cancel := context.WithCancel(context.Background())
	prefsPath := filepath.Join(storage.ResolveLogsDir(), "ui_preferences.json")
	prefs, err := preferences.LoadUIPreferences(prefsPath)
	if err != nil || prefs == nil {
		t := true
		f := false
		prefs = &preferences.UIPreferences{
			Theme:           "dark",
			Language:        "vi",
			MaskAccounts:    false,
			AutoSwitch:      &t,
			CodexAutoSwitch: &t,
			AlwaysOnTop:     &f,
		}
	}
	if prefs.Theme != "dark" && prefs.Theme != "light" {
		prefs.Theme = "dark"
	}

	b := &Backend{
		ctx:         ctx,
		cancel:      cancel,
		prefsPath:   prefsPath,
		prefs:       prefs,
		oauthStatus: map[string]OAuthStatusDTO{},
		updaterSvc:  updater.NewService(updater.Config{CurrentVersion: version.Version}),
		updState:    newAppUpdaterState(),
		meta:        newMetaStore(),
		extra:       newExtraStore(),
		desktopCfg:  newDesktopSettingsStore(),
		suite:       newSuiteStore(),
	}
	b.initEngines()
	go func() {
		select {
		case <-time.After(6 * time.Second):
			ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
			defer cancel()
			b.checkGitHubRelease(ctx)
		case <-b.ctx.Done():
		}
	}()
	return b
}

func (b *Backend) initEngines() {
	// Antigravity engine
	agDir := agstore.GetDefaultRootStoreDir()
	b.agStoreDir = agDir
	if mgr, err := agmgr.NewAccountManager(agDir); err == nil {
		agLogDir := filepath.Join(storage.ResolveLogsDir(), "quota_log")
		agtel.PruneDailyQuotaLogs(agLogDir, 7)
		cache := agtel.NewQuotaCache(agtel.GetTodayQuotaLogPath(agLogDir))
		_ = cache.LoadFromDisk()
		qClient := agtel.NewQuotaClient(agconn.NewGoogleOAuthRefresher("", "", "", nil))
		pool := agtel.NewTelemetryPool(qClient, cache, agtel.NewStoreAccountSource(mgr.Store()))
		if emails, lerr := mgr.Store().ListAccounts(); lerr == nil {
			for _, em := range emails {
				if existing, ok := cache.Get(em); ok && existing != nil {
					pool.HydrateTosStateFromStore(em, existing)
					cache.Update(existing)
				}
			}
		}
		loop := agtel.NewAutoTelemetryLoop(pool, 60*time.Second)
		autoCtrl := agauto.NewAutomationController(mgr, pool, cache)
		autoCtrl.AccountPool = func() preferences.AccountPool {
			b.mu.RLock()
			defer b.mu.RUnlock()
			return b.prefs.AGPool
		}
		autoCtrl.SetEnabled(b.prefs.IsAutoSwitchEnabled())
		autoCtrl.SetQuotaRefresh(loop.TriggerNow)

		b.agMgr = mgr
		b.agCache = cache
		b.agPool = pool
		b.agLoop = loop
		b.agAutoCtrl = autoCtrl
		b.agSwitchGate = agauto.NewSwitchGate(agauto.GetDefaultSwitchGateName())

		loop.SetUpdateCallback(func(_ []*agtel.AccountQuotaData) {
			ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
			defer cancel()
			if ov, oerr := mgr.SyncAndGetAccountStates(ctx); oerr == nil {
				b.mu.Lock()
				b.agOverview = ov
				b.mu.Unlock()
			}
		})
		autoCtrl.Start(b.ctx)
		loop.Start(b.ctx)
		go func() {
			ctx, cancel := context.WithTimeout(b.ctx, 12*time.Second)
			defer cancel()
			if ov, err := mgr.SyncAndGetAccountStates(ctx); err == nil {
				b.mu.Lock()
				b.agOverview = ov
				b.mu.Unlock()
			}
			_, _ = pool.PollAll(b.ctx)
		}()
	} else {
		b.appendAppLog("ERROR", "Antigravity init error: "+err.Error())
	}

	// Codex engine (full stack matching The_CompanyS.exe InitDefaultEngine)
	wd, _ := os.Getwd()
	exe, _ := os.Executable()
	cxDir := storage.ResolveCodexStoreDir("", wd, exe)
	b.cxStoreDir = cxDir
	if st, err := cxstore.NewAccountStore(cxDir); err == nil {
		desktopPaths, _ := cxconn.ResolveDesktopPaths("")
		activeAuthPath := cxrel.ResolveDefaultCodexAuthPath()
		codexHome := desktopPaths.CodexHome
		if strings.TrimSpace(codexHome) == "" && activeAuthPath != "" {
			codexHome = filepath.Dir(activeAuthPath)
		}
		gate := &cxmodel.Coordinator{}
		brokerClient := cxbroker.NewClient(cxbroker.NormalizeCodexHome(codexHome))
		ipcClient := cxipc.NewClient(b.ctx, nil)
		desktop := cxrel.NewWindowsChatGPTLifecycle(activeAuthPath)
		desktop.SetBrokerClient(brokerClient)
		if installRoot := strings.TrimSpace(paths.InstallRootDir()); installRoot != "" {
			desktop.SetInstallRoot(installRoot)
		}
		rel := cxrel.NewSessionReloader(st, activeAuthPath, desktop, gate)
		_ = rel.RecoverPendingJournals()

		switchGate := cxauto.NewSwitchGate("")
		collector := cxcont.NewCollector(desktopPaths, ipcClient, brokerClient)
		dispatcher := cxcont.NewDispatcher(ipcClient, brokerClient, desktop.OpenThread)
		switchSvc, swErr := cxswitch.NewService(cxswitch.Config{
			AppContext: b.ctx,
			Gate:       switchGate,
			Reloader:   rel,
			Collector:  collector,
			Dispatcher: dispatcher,
			Runtime:    codexIPCRuntimeAdapter{client: ipcClient},
			Broker:     brokerClient,
			Desktop:    desktop,
		})
		if swErr != nil {
			b.appendAppLog("ERROR", "Codex switch service init error: "+swErr.Error())
		}

		mgr, mgrErr := cxmgr.NewAccountManager(cxmgr.AccountManagerConfig{
			Store:          st,
			ActiveAuthPath: activeAuthPath,
			Reloader:       rel,
			Switcher:       switchSvc,
			Gate:           gate,
		})
		if mgrErr != nil {
			b.appendAppLog("ERROR", "Codex account manager init error: "+mgrErr.Error())
		}
		oauthMgr, _ := cxmgr.NewOAuthManager(cxmgr.OAuthManagerConfig{
			Store: st,
			Gate:  gate,
		})

		cxQuotaLogDir := filepath.Join(storage.ResolveLogsDir(), "codex_quota_log")
		cache, cacheErr := cxtel.NewQuotaCacheWithDir(cxQuotaLogDir)
		if cacheErr != nil || cache == nil {
			cache = cxtel.NewQuotaCache()
		} else {
			_ = cache.LoadFromDisk(st)
			_ = cache.PruneDailyLogs(7)
		}
		qClient := cxtel.NewQuotaClient(st)
		pool := cxtel.NewTelemetryPool(qClient, cache, st, 250*time.Millisecond)
		resetSvc := cxtel.NewResetService(qClient, st, cache, filepath.Join(storage.ResolveLogsDir(), "codex_reset_operations"))

		autoCtrl := cxauto.NewAutomationController(cxauto.ControllerConfig{
			Store:           st,
			Reloader:        rel,
			Switcher:        switchSvc,
			Gate:            switchGate,
			Pool:            pool,
			Cache:           cache,
			PreferencesPath: b.prefsPath,
			SqlitePath:      desktopPaths.HistoryDBPath,
			Broker:          brokerClient,
			TimelineDir:     filepath.Join(storage.ResolveLogsDir(), "codex_timeline"),
		})
		autoCtrl.AccountPool = func() preferences.AccountPool {
			b.mu.RLock()
			defer b.mu.RUnlock()
			return b.prefs.CodexPool
		}
		autoCtrl.SetEnabled(b.prefs.IsCodexAutoSwitchEnabled())

		coord := cxtel.NewRefreshCoordinator(pool, cxtel.CoordinatorOptions{
			Interval: 5 * time.Minute,
			OnComplete: func(_ cxtel.RefreshResult) {
				if mgr != nil {
					if cards, cerr := mgr.ListCards(); cerr == nil {
						b.mu.Lock()
						b.cxCards = cards
						b.mu.Unlock()
						for _, c := range cards {
							if c != nil {
								if q, ok := cache.Get(c.Email); ok && q != nil {
									autoCtrl.OnTelemetryUpdate(c.Email, q)
								}
							}
						}
					}
				}
			},
		})

		b.cxStore = st
		b.cxMgr = mgr
		b.cxOAuth = oauthMgr
		b.cxSwitchSvc = switchSvc
		b.cxBroker = brokerClient
		b.cxIPC = ipcClient
		b.cxDesktop = desktop
		b.cxCache = cache
		b.cxPool = pool
		b.cxCoord = coord
		b.cxResetSvc = resetSvc
		b.cxAutoCtrl = autoCtrl

		_ = autoCtrl.Start(b.ctx)
		_ = coord.Start(b.ctx)

		go func() {
			if mgr != nil {
				_ = mgr.BootstrapActiveSession()
				if cards, err := mgr.ListCards(); err == nil {
					b.mu.Lock()
					b.cxCards = cards
					b.mu.Unlock()
				}
			}
			coord.RequestBatch(cxtel.RefreshSourceAuto)
		}()

		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			probe := func() {
				pctx, pcancel := context.WithTimeout(b.ctx, 3*time.Second)
				running, _, _ := desktop.IsRunning(pctx)
				pcancel()
				cliRunning := detectCodexCLIRunning()
				b.mu.Lock()
				b.cxDesktopOn = running
				b.cxCLIOn = cliRunning
				b.mu.Unlock()
			}
			probe()
			for {
				select {
				case <-b.ctx.Done():
					return
				case <-ticker.C:
					probe()
				}
			}
		}()
	} else {
		b.appendAppLog("ERROR", "Codex store init error: "+err.Error())
	}
}

func (b *Backend) StartHTTP() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	b.listener = ln

	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", b.handleGetState)
	mux.HandleFunc("/api/preferences", b.handleUpdatePrefs)
	mux.HandleFunc("POST /api/account-pool", b.handleAccountPool)

	mux.HandleFunc("/api/ag/refresh-all", b.handleAGRefreshAll)
	mux.HandleFunc("/api/ag/refresh", b.handleAGRefreshOne)
	mux.HandleFunc("/api/ag/switch", b.handleAGSwitch)
	mux.HandleFunc("/api/ag/toggle", b.handleAGToggle)
	mux.HandleFunc("/api/ag/delete", b.handleAGDelete)
	mux.HandleFunc("/api/ag/capture", b.handleAGCapture)
	mux.HandleFunc("/api/ag/import-token", b.handleAGImportToken)
	mux.HandleFunc("/api/ag/import-batch", b.handleAGImportBatch)
	mux.HandleFunc("/api/ag/oauth", b.handleAGOAuth)
	mux.HandleFunc("/api/oauth/status", b.handleOAuthStatus)
	mux.HandleFunc("/api/ag/scan-chrome", b.handleAGScanChrome)
	mux.HandleFunc("/api/ag/export", b.handleAGExport)

	mux.HandleFunc("/api/codex/refresh-all", b.handleCodexRefreshAll)
	mux.HandleFunc("/api/codex/refresh", b.handleCodexRefreshOne)
	mux.HandleFunc("/api/codex/switch", b.handleCodexSwitch)
	mux.HandleFunc("/api/codex/toggle", b.handleCodexToggle)
	mux.HandleFunc("/api/codex/delete", b.handleCodexDelete)
	mux.HandleFunc("/api/codex/oauth", b.handleCodexOAuth)
	mux.HandleFunc("/api/codex/import", b.handleCodexImport)
	mux.HandleFunc("/api/codex/import-local", b.handleCodexImportLocal)
	mux.HandleFunc("/api/codex/export", b.handleCodexExport)

	mux.HandleFunc("/api/meta/tags", b.handleSetTags)
	mux.HandleFunc("/api/meta/note", b.handleSetNote)
	mux.HandleFunc("/api/history", b.handleGetHistory)
	mux.HandleFunc("/api/history/clear", b.handleClearHistory)
	mux.HandleFunc("/api/recycle-bin", b.handleRecycleBinList)
	mux.HandleFunc("/api/recycle-bin/restore", b.handleRecycleBinRestore)
	mux.HandleFunc("/api/recycle-bin/purge", b.handleRecycleBinPurge)
	mux.HandleFunc("/api/wakeup", b.handleWakeup)
	mux.HandleFunc("/api/token-usage", b.handleTokenUsage)
	mux.HandleFunc("/api/ag/desktop-settings", b.handleDesktopSettings)
	mux.HandleFunc("/api/instances", b.handleInstances)
	mux.HandleFunc("/api/wakeup-tasks", b.handleWakeupTasks)
	mux.HandleFunc("/api/wakeup-history", b.handleWakeupHistory)
	mux.HandleFunc("/api/groups", b.handleAccountGroups)
	mux.HandleFunc("/api/codex/providers", b.handleCodexProviders)
	mux.HandleFunc("/api/verification/run", b.handleVerificationRun)
	mux.HandleFunc("/api/mcp", b.handleMcp)
	mux.HandleFunc("/api/logs", b.handleLogs)
	mux.HandleFunc("/api/logs/open-dir", b.handleOpenLogsDir)

	mux.HandleFunc("/api/system/open-folder", b.handleOpenFolder)
	mux.HandleFunc("/api/system/open-terminal", b.handleOpenTerminal)
	mux.HandleFunc("/api/system/launch-app", b.handleLaunchApp)
	mux.HandleFunc("/api/system/open-url", b.handleOpenURL)
	mux.HandleFunc("/api/system/check-update", b.handleCheckUpdate)
	mux.HandleFunc("/api/updater/status", b.handleUpdaterStatus)
	mux.HandleFunc("/api/updater/check", b.handleUpdaterCheck)
	mux.HandleFunc("/api/updater/install", b.handleUpdaterInstall)
	mux.HandleFunc("/api/ceokit/sync", b.handleCeoKitSync)

	sfs, err := staticFS()
	if err != nil {
		return "", err
	}
	fileSrv := http.FileServer(http.FS(sfs))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(sfs, p); err != nil {
			r.URL.Path = "/"
		}
		fileSrv.ServeHTTP(w, r)
	})

	b.httpServer = &http.Server{Handler: mux}
	go func() {
		_ = b.httpServer.Serve(ln)
	}()
	return fmt.Sprintf("http://%s/", ln.Addr().String()), nil
}

func (b *Backend) Close() {
	b.cancel()
	if b.agLoop != nil {
		b.agLoop.Stop()
	}
	if b.agAutoCtrl != nil {
		b.agAutoCtrl.Stop()
	}
	if b.cxCoord != nil {
		b.cxCoord.Stop()
	}
	if b.cxAutoCtrl != nil {
		b.cxAutoCtrl.Stop()
	}
	if b.cxSwitchSvc != nil {
		b.cxSwitchSvc.Close()
	}
	if b.cxBroker != nil {
		_ = b.cxBroker.Close()
	}
	if b.cxIPC != nil {
		_ = b.cxIPC.Close()
	}
	if b.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = b.httpServer.Shutdown(ctx)
	}
}

func cxtelRefreshManual() cxtel.RefreshRequest {
	return cxtel.RefreshRequest{Source: cxtel.RefreshSourceManual}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func formatCountdown(resetAt time.Time) string {
	if resetAt.IsZero() {
		return ""
	}
	d := time.Until(resetAt)
	if d <= 0 {
		return ""
	}
	totalMin := int(d.Minutes())
	days := totalMin / (60 * 24)
	hours := (totalMin % (60 * 24)) / 60
	mins := totalMin % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", mins)
}

func pctPtr(f float64, valid bool) *float64 {
	if !valid {
		return nil
	}
	v := f * 100
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return &v
}

func (b *Backend) prefsDTO() PreferencesDTO {
	b.mu.RLock()
	defer b.mu.RUnlock()
	alwaysTop := b.prefs.AlwaysOnTop != nil && *b.prefs.AlwaysOnTop
	return PreferencesDTO{
		AGPool: b.prefs.AGPool, CodexPool: b.prefs.CodexPool,
		Theme:           b.prefs.Theme,
		Language:        b.prefs.Language,
		MaskEmails:      b.prefs.MaskAccounts,
		AlwaysOnTop:     alwaysTop,
		AGAutoSwitch:    b.prefs.IsAutoSwitchEnabled(),
		CodexAutoSwitch: b.prefs.IsCodexAutoSwitchEnabled(),
		DefaultTerminal: b.prefs.GetDefaultTerminal(),
	}
}

func detectAvailableTerminals() []string {
	if runtime.GOOS == "windows" {
		out := []string{"system", "cmd", "PowerShell"}
		if _, err := exec.LookPath("pwsh"); err == nil {
			out = append(out, "pwsh")
		}
		if _, err := exec.LookPath("wt"); err == nil {
			out = append(out, "wt")
		}
		return out
	}
	return []string{"system"}
}

func detectCodexCLIRunning() bool {
	procs, err := proc.FindProcesses("codex")
	if err != nil {
		return false
	}
	selfPID := os.Getpid()
	for _, p := range procs {
		if p.PID == selfPID {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(p.ExeName))
		if strings.Contains(name, "broker") || strings.Contains(name, "switchacc") {
			continue
		}
		if name == "codex.exe" || name == "codex" {
			return true
		}
	}
	return false
}

func (b *Backend) handleGetState(w http.ResponseWriter, _ *http.Request) {
	// Refresh light snapshots
	var agItems []AntigravityAccountDTO
	var ideOnline, cliOnline bool
	var agServerPort int

	if b.agMgr != nil {
		ctx, cancel := context.WithTimeout(b.ctx, 3*time.Second)
		ov, err := b.agMgr.SyncAndGetAccountStates(ctx)
		cancel()
		if err == nil && ov != nil {
			b.mu.Lock()
			b.agOverview = ov
			b.mu.Unlock()
		}
		b.mu.RLock()
		curOv := b.agOverview
		b.mu.RUnlock()

		if curOv != nil {
			ideOnline = curOv.LanguageServerRunning
			cliOnline = curOv.CLIRunning || b.agMgr.HasRunningCLI()
			if curOv.ServerInfo != nil {
				agServerPort = curOv.ServerInfo.Port
			}
			for _, acc := range curOv.Accounts {
				var q *agtel.AccountQuotaData
				if b.agCache != nil {
					q, _ = b.agCache.Get(acc.Email)
				}
				am := b.meta.Get("antigravity", acc.Email)
				dto := AntigravityAccountDTO{
					ID:             acc.Email,
					Email:          acc.Email,
					Tier:           acc.Tier,
					IsCurrent:      acc.IsActive,
					Disabled:       strings.EqualFold(acc.Status, agstore.AccountStatusOff) || strings.EqualFold(acc.Status, "disabled"),
					LastSwitchedAt: am.LastSwitchedAt,
					Tags:           am.Tags,
					Note:           am.Note,
					Credits:        "0",
				}
				if dto.Tags == nil {
					dto.Tags = []string{}
				}
				if dto.Tier == "" {
					dto.Tier = "FREE"
				}
				if q != nil {
					dto.ProjectID = q.ProjectID
					if q.Tier != "" {
						dto.Tier = q.Tier
					}
					if !q.LastUpdated.IsZero() {
						dto.LastUpdated = q.LastUpdated.Local().Format("02/01/2006 15:04")
					}
					dto.IsForbidden = q.IsForbidden
					dto.IsGcpTos = q.IsGcpTos
					dto.QuotaStale = q.QuotaSummaryStale
					dto.ValidationURL = strings.TrimSpace(q.ValidationURL)
					if dto.ValidationURL == "" && q.QuotaError != nil {
						dto.ValidationURL = strings.TrimSpace(q.QuotaError.ValidationURL)
					}

					hasQuotaData := len(q.Models) > 0 || len(q.RawBuckets) > 0 || q.Gemini.ModelID != "" || q.Claude.ModelID != ""
					rawErr := strings.TrimSpace(q.ErrorMessage)
					if rawErr == "" {
						rawErr = strings.TrimSpace(q.QuotaSummaryError)
					}
					if rawErr == "" && q.QuotaError != nil {
						rawErr = strings.TrimSpace(q.QuotaError.Error())
					}
					errKind := ""
					if q.QuotaError != nil {
						errKind = strings.ToUpper(strings.TrimSpace(q.QuotaError.ErrorKind))
					}
					lowErr := strings.ToLower(rawErr)
					lowTos := strings.ToLower(strings.TrimSpace(q.TosReason))

					switch {
					case dto.ValidationURL != "" || errKind == "VALIDATION_REQUIRED" || strings.Contains(lowErr, "verify your account"):
						dto.WarningKind = "verification_required"
						dto.WarningTitle = "Yêu cầu xác minh"
						dto.WarningDetail = firstNonEmpty(rawErr, q.TosReason, "Mã lỗi: VALIDATION_REQUIRED\nTài khoản cần hoàn tất xác minh trên web để tiếp tục truy vấn hạn mức.")
						dto.Error = "Tài khoản yêu cầu xác minh web (VALIDATION_REQUIRED)."
					case strings.Contains(lowTos, "google_tos_not_supported_by_client") || strings.Contains(lowTos, "does not support google tos"):
						dto.WarningKind = "client_tos_unsupported"
						dto.WarningTitle = "Giới hạn OAuth"
						dto.WarningDetail = "Mã lỗi: GOOGLE_TOS_NOT_SUPPORTED_BY_CLIENT\nPhản hồi API: " + strings.TrimSpace(q.TosReason) + "\nKhuyến nghị: Xác thực lại qua OAuth Google để đồng bộ gói dịch vụ và hạn mức chi tiết."
						dto.Error = "OAuth Client hiện tại không hỗ trợ"
					case q.TosBlocked || errKind == "TOS_VIOLATION":
						dto.WarningKind = "tos_violation"
						dto.WarningTitle = "Vi phạm TOS"
						dto.WarningDetail = firstNonEmpty(q.TosReason, rawErr, "Mã lỗi: TOS_VIOLATION\nTài khoản bị hạn chế theo điều khoản dịch vụ của Google.")
						dto.Error = "Tài khoản bị hạn chế theo điều khoản dịch vụ (TOS_VIOLATION)."
					case strings.EqualFold(string(q.Status), "unauthorized") || (q.QuotaError != nil && q.QuotaError.Code == 401) || strings.Contains(lowErr, "invalid_grant") || strings.Contains(lowErr, "revoked"):
						dto.WarningKind = "auth_invalid"
						dto.WarningTitle = "Lỗi xác thực"
						dto.WarningDetail = firstNonEmpty(rawErr, "Mã lỗi: invalid_grant (HTTP 401)\nPhiên OAuth đã hết hạn hoặc bị thu hồi. Vui lòng xác thực lại.")
						dto.Error = "Phiên OAuth đã hết hạn hoặc bị thu hồi (invalid_grant)."
					case strings.Contains(lowErr, "not available in your location") || strings.Contains(lowErr, "region_ineligible"):
						dto.WarningKind = "region_ineligible"
						dto.WarningTitle = "Giới hạn khu vực"
						dto.WarningDetail = firstNonEmpty(rawErr, "Mã lỗi: REGION_INELIGIBLE\nTài khoản không khả dụng tại khu vực hiện tại.")
						dto.Error = "Tài khoản không khả dụng tại khu vực hiện tại (REGION_INELIGIBLE)."
					case q.IsForbidden:
						dto.WarningKind = "forbidden"
						dto.WarningTitle = "403"
						dto.WarningDetail = firstNonEmpty(rawErr, "HTTP 403 Forbidden - Tài khoản không có quyền truy cập Gemini Code Assist.")
						dto.Error = "API từ chối truy cập (HTTP 403 Forbidden)."
					case errKind == "SUBSCRIPTION_REQUIRED" || strings.Contains(lowErr, "valid license") || strings.Contains(lowErr, "#3501"):
						if !hasQuotaData {
							dto.WarningKind = "subscription_required"
							dto.WarningTitle = "Thiếu giấy phép"
							dto.WarningDetail = rawErr
							dto.Error = "Tài khoản không có giấy phép hợp lệ (SUBSCRIPTION_REQUIRED)."
						}
					case q.QuotaSummaryStale && rawErr != "":
						dto.WarningKind = "quota_stale"
						dto.WarningTitle = "Hạn mức đã cũ"
						dto.WarningDetail = rawErr
						dto.Error = "Không thể đồng bộ hạn mức mới nhất. Kiểm tra mạng hoặc thử làm mới lại."
					case rawErr != "":
						dto.WarningKind = "query_failed"
						dto.WarningTitle = "Lỗi truy vấn"
						dto.WarningDetail = rawErr
						dto.Error = rawErr
					case !hasQuotaData:
						dto.WarningKind = "query_failed"
						dto.WarningTitle = "Chưa có dữ liệu"
						dto.WarningDetail = "Chưa nhận được dữ liệu hạn mức từ API. Nhấn Làm mới để thử lại."
						dto.Error = "Chưa có dữ liệu hạn mức từ API."
					}
					if len(q.Credits) > 0 && q.Credits[0].CreditAmount != "" {
						dto.Credits = q.Credits[0].CreditAmount
					}

					hasGem := q.Gemini.FiveHourFraction > 0 || q.Gemini.WeeklyFraction > 0 || !q.Gemini.FiveHourReset.IsZero() || !q.Gemini.ResetTime.IsZero() || q.Gemini.RemainingFraction > 0
					gem5 := q.Gemini.FiveHourFraction
					if gem5 == 0 && q.Gemini.RemainingFraction > 0 {
						gem5 = q.Gemini.RemainingFraction
					}
					gemW := q.Gemini.WeeklyFraction
					if gemW == 0 && q.Gemini.RemainingFraction > 0 {
						gemW = q.Gemini.RemainingFraction
					}
					dto.Gemini5h = QuotaBucketDTO{
						Key:        "gemini:5h",
						Label:      "5h",
						Percentage: pctPtr(gem5, hasGem && !q.Gemini.FiveHourDisabled),
						ResetText:  formatCountdown(q.Gemini.FiveHourReset),
					}
					dto.GeminiWeekly = QuotaBucketDTO{
						Key:        "gemini:weekly",
						Label:      "Tuần",
						Percentage: pctPtr(gemW, hasGem && !q.Gemini.WeeklyDisabled),
						ResetText:  formatCountdown(q.Gemini.WeeklyReset),
					}

					hasCl := q.Claude.FiveHourFraction > 0 || q.Claude.WeeklyFraction > 0 || !q.Claude.FiveHourReset.IsZero() || !q.Claude.ResetTime.IsZero() || q.Claude.RemainingFraction > 0
					cl5 := q.Claude.FiveHourFraction
					if cl5 == 0 && q.Claude.RemainingFraction > 0 {
						cl5 = q.Claude.RemainingFraction
					}
					clW := q.Claude.WeeklyFraction
					if clW == 0 && q.Claude.RemainingFraction > 0 {
						clW = q.Claude.RemainingFraction
					}
					dto.Claude5h = QuotaBucketDTO{
						Key:        "claude:5h",
						Label:      "5h",
						Percentage: pctPtr(cl5, hasCl && !q.Claude.FiveHourDisabled),
						ResetText:  formatCountdown(q.Claude.FiveHourReset),
					}
					dto.ClaudeWeekly = QuotaBucketDTO{
						Key:        "claude:weekly",
						Label:      "Tuần",
						Percentage: pctPtr(clW, hasCl && !q.Claude.WeeklyDisabled),
						ResetText:  formatCountdown(q.Claude.WeeklyReset),
					}
				}
				agItems = append(agItems, dto)
			}
		}
	}
	if agItems == nil {
		agItems = []AntigravityAccountDTO{}
	}

	var cxItems []CodexAccountDTO
	if b.cxMgr != nil {
		cards, err := b.cxMgr.ListCards()
		if err == nil {
			b.mu.Lock()
			b.cxCards = cards
			b.mu.Unlock()
		}
		b.mu.RLock()
		curCards := b.cxCards
		b.mu.RUnlock()

		for _, card := range curCards {
			if card == nil {
				continue
			}
			var q *cxtel.CodexQuotaData
			if b.cxCache != nil {
				q, _ = b.cxCache.Get(card.Email)
			}
			cm := b.meta.Get("codex", card.Email)
			dto := CodexAccountDTO{
				ID:             card.Email,
				Email:          card.Email,
				Plan:           card.PlanType,
				IsCurrent:      card.State == cxmodel.AccountStateActive,
				Disabled:       strings.EqualFold(card.Status, "off") || strings.EqualFold(card.Status, "disabled"),
				LastSwitchedAt: cm.LastSwitchedAt,
				Tags:           cm.Tags,
				Note:           cm.Note,
			}
			if dto.Tags == nil {
				dto.Tags = []string{}
			}
			if dto.Plan == "" {
				dto.Plan = "FREE"
			}
			if q != nil {
				if q.PlanType != "" {
					dto.Plan = q.PlanType
				}
				if !q.FetchedAt.IsZero() {
					dto.LastUpdated = q.FetchedAt.Local().Format("02/01/2006 15:04")
				}
				if q.IsError {
					dto.Error = q.ErrorMessage
				}
				dto.Quota5h = QuotaBucketDTO{
					Key:        "codex:5h",
					Label:      "5h",
					Percentage: pctPtr(q.Fraction5h, q.HasData && !q.IsWeeklyOnly && q.Fraction5h >= 0),
					ResetText:  formatCountdown(q.Reset5h),
				}
				dto.QuotaWeekly = QuotaBucketDTO{
					Key:        "codex:weekly",
					Label:      "Tuần",
					Percentage: pctPtr(q.FractionWeek, q.HasData && q.FractionWeek >= 0),
					ResetText:  formatCountdown(q.ResetWeek),
				}
			}
			cxItems = append(cxItems, dto)
		}
	}
	if cxItems == nil {
		cxItems = []CodexAccountDTO{}
	}

	localEndpoint := ""
	if b.listener != nil {
		localEndpoint = "http://" + b.listener.Addr().String()
	}

	writeJSON(w, AppStateDTO{
		Version:            version.Version,
		GitCommit:          version.GitCommit,
		AGStoreDir:         b.agStoreDir,
		CodexStoreDir:      b.cxStoreDir,
		LocalEndpoint:      localEndpoint,
		AGServerPort:       agServerPort,
		AGRecycleCount:     len(b.extra.ListBin("antigravity")),
		CodexRecycleCount:  len(b.extra.ListBin("codex")),
		AGSwitchCount:      len(b.meta.ListHistory("antigravity")),
		CodexSwitchCount:   len(b.meta.ListHistory("codex")),
		IDEOnline:          ideOnline,
		CLIOnline:          cliOnline,
		CodexDesktopOnline: b.cxDesktopOn,
		CodexCLIOnline:     b.cxCLIOn,
		AvailableTerminals: detectAvailableTerminals(),
		Preferences:        b.prefsDTO(),
		Antigravity:        agItems,
		Codex:              cxItems,
	})
}

func (b *Backend) handleCeoKitSync(w http.ResponseWriter, _ *http.Request) {
	ctx, cancel := context.WithTimeout(b.ctx, 20*time.Second)
	defer cancel()
	if err := provision.InstallOrSync(ctx, provision.Options{}); err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": "Đồng bộ CEO-Kit lỗi: " + err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đã đồng bộ CEO-Kit & AI Skills thành công"})
}

func (b *Backend) handleAccountPool(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Platform string            `json:"platform"`
		Members  map[string]string `json:"members"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Members == nil {
		http.Error(w, "missing members", http.StatusBadRequest)
		return
	}
	pool, err := preferences.NewAccountPool(req.Members)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	next := *b.prefs
	switch req.Platform {
	case "antigravity":
		next.AGPool = pool
	case "codex":
		next.CodexPool = pool
	default:
		http.Error(w, "invalid platform", http.StatusBadRequest)
		return
	}
	if err := preferences.SaveUIPreferences(b.prefsPath, &next); err != nil {
		http.Error(w, "could not save account pool", http.StatusInternalServerError)
		return
	}
	b.prefs.AGPool, b.prefs.CodexPool = next.AGPool, next.CodexPool
	writeJSON(w, map[string]bool{"ok": true})
}

func (b *Backend) handleUpdatePrefs(w http.ResponseWriter, r *http.Request) {
	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	if v, ok := patch["theme"].(string); ok && (v == "dark" || v == "light") {
		b.prefs.Theme = v
	}
	if v, ok := patch["language"].(string); ok && v != "" {
		b.prefs.Language = v
	}
	if v, ok := patch["maskEmails"].(bool); ok {
		b.prefs.MaskAccounts = v
	}
	if v, ok := patch["alwaysOnTop"].(bool); ok {
		b.prefs.AlwaysOnTop = &v
		if b.onAlwaysTop != nil {
			go b.onAlwaysTop(v)
		}
	}
	if v, ok := patch["agAutoSwitch"].(bool); ok {
		b.prefs.AutoSwitch = &v
		if b.agAutoCtrl != nil {
			b.agAutoCtrl.SetEnabled(v)
		}
	}
	if v, ok := patch["codexAutoSwitch"].(bool); ok {
		b.prefs.CodexAutoSwitch = &v
		if b.cxAutoCtrl != nil {
			b.cxAutoCtrl.SetEnabled(v)
		}
	}
	if v, ok := patch["defaultTerminal"].(string); ok && strings.TrimSpace(v) != "" {
		b.prefs.DefaultTerminal = strings.TrimSpace(v)
	}
	_ = preferences.SaveUIPreferences(b.prefsPath, b.prefs)
	b.mu.Unlock()
	writeJSON(w, b.prefsDTO())
}

// --- Antigravity endpoints ---

func (b *Backend) handleAGRefreshAll(w http.ResponseWriter, _ *http.Request) {
	if b.agPool == nil {
		http.Error(w, "Antigravity telemetry pool chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 45*time.Second)
	defer cancel()
	results, err := b.agPool.PollAll(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"ok":      true,
		"count":   len(results),
		"message": fmt.Sprintf("Đã làm mới hạn mức %d tài khoản Antigravity", len(results)),
	})
}

func (b *Backend) handleAGRefreshOne(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Email) == "" {
		http.Error(w, "missing email", http.StatusBadRequest)
		return
	}
	if b.agPool == nil {
		http.Error(w, "Antigravity telemetry pool chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	if _, err := b.agPool.PollAccount(ctx, req.Email); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if b.agCache != nil {
		_ = b.agCache.SaveToDisk()
	}
	writeJSON(w, map[string]any{"ok": true, "message": fmt.Sprintf("Đã làm mới %s", req.Email)})
}

func (b *Backend) handleAGSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Email) == "" {
		http.Error(w, "missing email", http.StatusBadRequest)
		return
	}
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	if b.agAutoCtrl != nil {
		b.agAutoCtrl.BeginManualSwitch()
		defer b.agAutoCtrl.EndManualSwitch()
	}

	gate := b.agSwitchGate
	if gate == nil {
		gate = agauto.NewSwitchGate(agauto.GetDefaultSwitchGateName())
	}

	isFree := false
	if b.agCache != nil {
		if q, ok := b.agCache.Get(req.Email); ok && q != nil {
			isFree = agtel.NormalizeTier(q.Tier) == agtel.TierFree
		}
	}
	opts := agmgr.SwitchOptions{
		TimelineDir:   storage.ResolveLogsDir(),
		IsFreeAccount: isFree,
	}

	ctx, cancel := context.WithTimeout(b.ctx, 35*time.Second)
	defer cancel()
	var res *agmgr.SwitchResult
	err := agauto.ExecuteSwitchWithGate(ctx, gate, func(gateCtx context.Context) error {
		var serr error
		res, serr = b.agMgr.SwitchAccountWithOptions(gateCtx, req.Email, opts)
		return serr
	})
	if err != nil {
		b.meta.RecordSwitch("antigravity", req.Email, "manual", false, err.Error())
		if errors.Is(err, agauto.ErrSwitchGateBusy) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if ov, oerr := b.agMgr.SyncAndGetAccountStates(ctx); oerr == nil {
		b.mu.Lock()
		b.agOverview = ov
		b.mu.Unlock()
	}
	msg := fmt.Sprintf("Đã chuyển sang %s", req.Email)
	if res != nil && res.Message != "" {
		msg = res.Message
	}
	b.meta.RecordSwitch("antigravity", req.Email, "manual", true, msg)
	writeJSON(w, map[string]any{"ok": true, "message": msg})
}

func (b *Backend) handleAGToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Disabled bool   `json:"disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if b.agMgr != nil {
		status := agstore.AccountStatusOn
		if req.Disabled {
			status = agstore.AccountStatusOff
		}
		if err := b.agMgr.SetAccountStatus(req.Email, status); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleAGDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if b.agMgr == nil {
		http.Error(w, "Antigravity chưa sẵn sàng", 503)
		return
	}
	tok, err := b.agMgr.Store().GetAccount(req.Email)
	if err == nil {
		err = b.extra.recycle("antigravity", req.Email, tok, func() error { return b.agMgr.RemoveAccount(req.Email) })
	}
	if err != nil {
		binError(w, err)
		return
	}
	if b.agCache != nil {
		b.agCache.Delete(req.Email)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleAGCapture(w http.ResponseWriter, _ *http.Request) {
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	ov, err := b.agMgr.SyncAndGetAccountStates(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b.mu.Lock()
	b.agOverview = ov
	b.mu.Unlock()
	if b.agPool != nil {
		go func() { _, _ = b.agPool.PollAll(b.ctx) }()
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đã đồng bộ phiên Antigravity hiện tại"})
}

func (b *Backend) handleAGImportToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email        string `json:"email"`
		RefreshToken string `json:"refreshToken"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	tok := strings.TrimSpace(req.RefreshToken)
	if email == "" || tok == "" {
		http.Error(w, "Email và Refresh Token không được để trống", http.StatusBadRequest)
		return
	}
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	if err := b.agMgr.Store().SaveAccount(email, &agmodel.TokenData{
		Email:        email,
		RefreshToken: tok,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if b.agPool != nil {
		go func() { _, _ = b.agPool.PollAccount(b.ctx, email) }()
	}
	writeJSON(w, map[string]any{"ok": true, "message": fmt.Sprintf("Đã lưu tài khoản %s", email)})
}

// --- Codex endpoints ---

func (b *Backend) handleCodexRefreshAll(w http.ResponseWriter, _ *http.Request) {
	if b.cxPool == nil {
		http.Error(w, "Codex telemetry pool chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 45*time.Second)
	defer cancel()
	res := b.cxPool.Run(ctx, cxtel.RefreshRequest{Source: cxtel.RefreshSourceManual}, nil)
	if b.cxMgr != nil {
		if cards, cerr := b.cxMgr.ListCards(); cerr == nil {
			b.mu.Lock()
			b.cxCards = cards
			b.mu.Unlock()
			if b.cxAutoCtrl != nil && b.cxCache != nil {
				for _, c := range cards {
					if c != nil {
						if q, ok := b.cxCache.Get(c.Email); ok && q != nil {
							b.cxAutoCtrl.OnTelemetryUpdate(c.Email, q)
						}
					}
				}
			}
		}
	}
	writeJSON(w, map[string]any{
		"ok":      true,
		"count":   len(res.Accounts),
		"message": fmt.Sprintf("Đã làm mới hạn mức %d tài khoản Codex", len(res.Accounts)),
	})
}

func (b *Backend) handleCodexRefreshOne(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	if b.cxPool == nil {
		http.Error(w, "Codex telemetry pool chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	data, err := b.cxPool.PollAccount(ctx, req.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if b.cxCache != nil {
		_ = b.cxCache.SaveToDisk()
	}
	if b.cxAutoCtrl != nil && data != nil {
		b.cxAutoCtrl.OnTelemetryUpdate(req.ID, data)
	}
	writeJSON(w, map[string]any{"ok": true, "message": fmt.Sprintf("Đã làm mới %s", req.ID)})
}

func (b *Backend) handleCodexSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	if b.cxMgr == nil {
		http.Error(w, "Codex engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 90*time.Second)
	defer cancel()
	res, err := b.cxMgr.SwitchAccount(ctx, req.ID)
	if err != nil {
		b.meta.RecordSwitch("codex", req.ID, "manual", false, err.Error())
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	msg := fmt.Sprintf("Đã chuyển Codex sang %s", req.ID)
	if strings.TrimSpace(res.BrokerWarning) != "" {
		msg = fmt.Sprintf("%s (Cảnh báo broker: %s)", msg, strings.TrimSpace(res.BrokerWarning))
	}
	b.meta.RecordSwitch("codex", req.ID, "manual", true, msg)
	writeJSON(w, map[string]any{
		"ok":            true,
		"message":       msg,
		"brokerWarning": res.BrokerWarning,
	})
}

func (b *Backend) handleCodexToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string `json:"id"`
		Disabled *bool  `json:"disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" || req.Disabled == nil {
		http.Error(w, "Thiếu tài khoản hoặc trạng thái", http.StatusBadRequest)
		return
	}
	if b.cxMgr == nil {
		http.Error(w, "Codex chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	if err := b.cxMgr.SetDisabled(req.ID, *req.Disabled); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleCodexDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if b.cxMgr == nil || b.cxStore == nil {
		http.Error(w, "Codex chưa sẵn sàng", 503)
		return
	}
	env, err := b.cxStore.GetAccount(req.ID)
	if err == nil {
		err = b.extra.recycle("codex", req.ID, env, func() error { return b.cxMgr.DeleteAccount(req.ID) })
	}
	if err != nil {
		binError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) setOAuthStatus(platform, status, email, msg, authURL string) {
	b.mu.Lock()
	if b.oauthStatus == nil {
		b.oauthStatus = map[string]OAuthStatusDTO{}
	}
	b.oauthStatus[platform] = OAuthStatusDTO{
		Platform:  platform,
		Status:    status,
		Email:     strings.TrimSpace(email),
		Message:   strings.TrimSpace(msg),
		AuthURL:   strings.TrimSpace(authURL),
		UpdatedAt: time.Now().UnixMilli(),
	}
	b.mu.Unlock()
}

func (b *Backend) handleOAuthStatus(w http.ResponseWriter, r *http.Request) {
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if platform == "" {
		platform = "antigravity"
	}
	if r.Method == http.MethodPost {
		if platform == "codex" && b.cxOAuth != nil {
			_ = b.cxOAuth.CancelActiveLogin()
		}
		b.setOAuthStatus(platform, "idle", "", "", "")
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	b.mu.RLock()
	st, ok := b.oauthStatus[platform]
	b.mu.RUnlock()
	if !ok {
		st = OAuthStatusDTO{Platform: platform, Status: "idle"}
	}
	writeJSON(w, st)
}

func (b *Backend) handleCodexOAuth(w http.ResponseWriter, _ *http.Request) {
	if b.cxOAuth == nil {
		http.Error(w, "Codex OAuth chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	b.setOAuthStatus("codex", "pending", "", "Đang mở trình duyệt để xác thực tài khoản Codex...", "")
	attempt, err := b.cxOAuth.BeginLogin(b.ctx, "add", "", "")
	if err != nil {
		b.setOAuthStatus("codex", "error", "", "Không thể khởi tạo OAuth Codex: "+err.Error(), "")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	subCh, unsub := attempt.Subscribe()
	defer unsub()

	authURL := ""
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()

waitLoop:
	for {
		select {
		case snap, ok := <-subCh:
			if !ok {
				break waitLoop
			}
			if u := strings.TrimSpace(snap.AuthURL); u != "" {
				authURL = u
				break waitLoop
			}
			if snap.LoginResult.Err != nil {
				b.setOAuthStatus("codex", "error", snap.LoginResult.Email, "Xác thực thất bại: "+snap.LoginResult.Err.Error(), "")
				b.appendAppLog("ERROR", "Codex OAuth lỗi: "+snap.LoginResult.Err.Error())
				http.Error(w, snap.LoginResult.Err.Error(), http.StatusInternalServerError)
				return
			}
		case res := <-attempt.DoneChan:
			if res.Err != nil {
				if res.Stage != "canceled" {
					b.setOAuthStatus("codex", "error", res.Email, "Xác thực thất bại: "+res.Err.Error(), authURL)
					b.appendAppLog("ERROR", "Codex OAuth lỗi: "+res.Err.Error())
				}
				http.Error(w, res.Err.Error(), http.StatusInternalServerError)
				return
			}
			email := strings.TrimSpace(res.Email)
			if email == "" {
				email = strings.TrimSpace(res.AccountID)
			}
			if b.cxCoord != nil {
				b.cxCoord.RequestBatch(cxtel.RefreshSourceManual)
			}
			b.setOAuthStatus("codex", "success", email, fmt.Sprintf("Xác thực thành công! Đã thêm tài khoản %s.", email), authURL)
			b.appendAppLog("INFO", "Codex OAuth thành công: "+email)
			writeJSON(w, map[string]any{"ok": true, "authUrl": authURL, "message": fmt.Sprintf("Xác thực thành công! Đã thêm tài khoản %s.", email)})
			return
		case <-timer.C:
			break waitLoop
		case <-b.ctx.Done():
			http.Error(w, "context canceled", http.StatusServiceUnavailable)
			return
		}
	}

	if authURL != "" {
		b.setOAuthStatus("codex", "pending", "", "Đang chờ hoàn tất đăng nhập Codex trên trình duyệt...", authURL)
		_ = browser.LaunchDefaultBrowser(nil, authURL)
	}

	go func(capturedURL string) {
		select {
		case res := <-attempt.DoneChan:
			if res.Err != nil {
				if res.Stage == "canceled" {
					return
				}
				b.setOAuthStatus("codex", "error", res.Email, "Xác thực thất bại: "+res.Err.Error(), capturedURL)
				b.appendAppLog("ERROR", "Codex OAuth lỗi: "+res.Err.Error())
				return
			}
			email := strings.TrimSpace(res.Email)
			if email == "" {
				email = strings.TrimSpace(res.AccountID)
			}
			if b.cxCoord != nil {
				b.cxCoord.RequestBatch(cxtel.RefreshSourceManual)
			}
			b.setOAuthStatus("codex", "success", email, fmt.Sprintf("Xác thực thành công! Đã thêm tài khoản %s.", email), capturedURL)
			b.appendAppLog("INFO", "Codex OAuth thành công: "+email)
		case <-b.ctx.Done():
		}
	}(authURL)

	writeJSON(w, map[string]any{
		"ok":      true,
		"authUrl": authURL,
		"message": "Đang mở trình duyệt đăng nhập Codex OAuth...",
	})
}

func (b *Backend) handleCodexImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RawJSON string `json:"rawJson"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if b.cxStore == nil {
		http.Error(w, "Codex store chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	trimmed := strings.TrimSpace(req.RawJSON)
	if trimmed == "" {
		http.Error(w, "Nội dung JSON trống", http.StatusBadRequest)
		return
	}

	var rawItems []json.RawMessage
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &rawItems); err != nil {
			http.Error(w, "Mảng JSON không hợp lệ: "+err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		rawItems = []json.RawMessage{json.RawMessage(trimmed)}
	}

	saved := 0
	var lastErr error
	for _, rawItem := range rawItems {
		rawTrimmed := bytes.TrimSpace(rawItem)
		if len(rawTrimmed) == 0 {
			continue
		}
		var env cxmodel.CodexAccountEnvelope
		if err := json.Unmarshal(rawTrimmed, &env); err != nil {
			lastErr = err
			continue
		}
		if len(bytes.TrimSpace(env.AuthData)) == 0 {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(rawTrimmed, &obj); err == nil {
				_, hasTokens := obj["tokens"]
				_, hasAuthMode := obj["auth_mode"]
				if hasTokens || hasAuthMode {
					env = cxmodel.CodexAccountEnvelope{
						AuthData: json.RawMessage(rawTrimmed),
					}
				}
			}
		}
		if strings.TrimSpace(env.Email) == "" {
			email, _, verr := cxmodel.ValidateAuth(env.AuthData)
			if verr != nil {
				lastErr = verr
				continue
			}
			env.Email = email
		}
		if err := b.cxStore.SaveAccount(env.Email, &env); err != nil {
			lastErr = err
			continue
		}
		var metadata AccountMeta
		if b.meta != nil && json.Unmarshal(rawTrimmed, &metadata) == nil {
			b.meta.importMeta("codex", env.Email, metadata)
		}
		saved++
	}
	if saved == 0 {
		msg := "Không lưu được tài khoản Codex nào"
		if lastErr != nil {
			msg += ": " + lastErr.Error()
		}
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	if b.cxPool != nil {
		go func() {
			_ = b.cxPool.Run(b.ctx, cxtel.RefreshRequest{Source: cxtel.RefreshSourceManual}, nil)
		}()
	}
	writeJSON(w, map[string]any{"ok": true, "message": fmt.Sprintf("Đã nhập %d tài khoản Codex", saved)})
}

func (b *Backend) handleCodexImportLocal(w http.ResponseWriter, _ *http.Request) {
	if b.cxMgr == nil {
		http.Error(w, "Codex engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	if err := b.cxMgr.BootstrapActiveSession(); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "Không tìm thấy phiên Codex cục bộ. Hãy đăng nhập Codex trước khi nhập.", http.StatusNotFound)
			return
		}
		http.Error(w, "Không đọc được phiên Codex cục bộ: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if b.cxPool != nil {
		go func() {
			_ = b.cxPool.Run(b.ctx, cxtel.RefreshRequest{Source: cxtel.RefreshSourceManual}, nil)
		}()
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đã đồng bộ phiên Codex cục bộ (~/.codex/auth.json)"})
}

func (b *Backend) handleAGImportBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Raw string `json:"raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	trimmed := strings.TrimSpace(req.Raw)
	if trimmed == "" {
		http.Error(w, "Dữ liệu trống", http.StatusBadRequest)
		return
	}

	type entry struct {
		AccountMeta
		Email        string `json:"email"`
		RefreshToken string `json:"refresh_token"`
		RefreshAlt   string `json:"refreshToken"`
		Token        string `json:"token"`
	}
	var parsed []entry
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal([]byte(trimmed), &parsed)
	} else if strings.HasPrefix(trimmed, "{") {
		var one entry
		if err := json.Unmarshal([]byte(trimmed), &one); err == nil {
			parsed = []entry{one}
		}
	} else {
		for _, line := range strings.Split(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			sep := "|"
			if !strings.Contains(line, "|") && strings.Contains(line, ",") {
				sep = ","
			}
			parts := strings.SplitN(line, sep, 2)
			if len(parts) == 2 {
				parsed = append(parsed, entry{
					Email:        strings.TrimSpace(parts[0]),
					RefreshToken: strings.TrimSpace(parts[1]),
				})
			}
		}
	}

	saved := 0
	for _, item := range parsed {
		email := strings.ToLower(strings.TrimSpace(item.Email))
		rt := strings.TrimSpace(item.RefreshToken)
		if rt == "" {
			rt = strings.TrimSpace(item.RefreshAlt)
		}
		if rt == "" {
			rt = strings.TrimSpace(item.Token)
		}
		if email == "" || rt == "" {
			continue
		}
		if err := b.agMgr.Store().SaveAccount(email, &agmodel.TokenData{
			Email:        email,
			RefreshToken: rt,
		}); err == nil {
			if b.meta != nil {
				b.meta.importMeta("antigravity", email, item.AccountMeta)
			}
			saved++
		}
	}
	if saved == 0 {
		http.Error(w, "Không tìm thấy cặp email/refresh_token hợp lệ nào", http.StatusBadRequest)
		return
	}
	if b.agPool != nil {
		go func() { _, _ = b.agPool.PollAll(b.ctx) }()
	}
	writeJSON(w, map[string]any{"ok": true, "message": fmt.Sprintf("Đã nhập %d tài khoản Antigravity", saved)})
}

func (b *Backend) handleAGOAuth(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	b.setOAuthStatus("antigravity", "pending", req.Email, "Đang chờ xác thực tài khoản Google trên trình duyệt...", "")
	urlCh := make(chan string, 1)
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 3*time.Minute)
		defer cancel()
		var capturedURL string
		res, err := b.agMgr.AuthenticateAccountViaOAuth(ctx, strings.TrimSpace(req.Email), func(authURL string) {
			capturedURL = authURL
			b.setOAuthStatus("antigravity", "pending", req.Email, "Đang chờ hoàn tất đăng nhập trên trình duyệt...", authURL)
			select {
			case urlCh <- authURL:
			default:
			}
		})
		if err != nil {
			b.setOAuthStatus("antigravity", "error", req.Email, "Xác thực thất bại: "+err.Error(), capturedURL)
			b.appendAppLog("ERROR", "Antigravity OAuth lỗi: "+err.Error())
			return
		}
		email := strings.TrimSpace(req.Email)
		if res != nil && strings.TrimSpace(res.Email) != "" {
			email = strings.TrimSpace(res.Email)
		}
		if b.agPool != nil && email != "" {
			_, _ = b.agPool.PollAccount(b.ctx, email)
		}
		if b.agPool != nil {
			go func() { _, _ = b.agPool.PollAll(b.ctx) }()
		}
		b.setOAuthStatus("antigravity", "success", email, fmt.Sprintf("Xác thực thành công! Đã thêm tài khoản %s và đồng bộ hạn mức.", email), capturedURL)
		b.appendAppLog("INFO", "Antigravity OAuth thành công: "+email)
	}()

	authURL := ""
	select {
	case authURL = <-urlCh:
	case <-time.After(2 * time.Second):
	}
	writeJSON(w, map[string]any{
		"ok":      true,
		"authUrl": authURL,
		"message": "Đang mở trình duyệt đăng nhập OAuth Google cho Antigravity...",
	})
}

func (b *Backend) handleAGScanChrome(w http.ResponseWriter, _ *http.Request) {
	if b.agMgr == nil {
		http.Error(w, "Antigravity engine chưa sẵn sàng", http.StatusServiceUnavailable)
		return
	}
	cands, err := b.agMgr.GetCandidateAccounts()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	type candDTO struct {
		Email    string `json:"email"`
		HasToken bool   `json:"hasToken"`
		Added    bool   `json:"added"`
	}
	out := make([]candDTO, 0, len(cands))
	for _, c := range cands {
		out = append(out, candDTO{
			Email:    c.Email,
			HasToken: c.HasToken,
			Added:    c.Added,
		})
	}
	writeJSON(w, map[string]any{"ok": true, "candidates": out})
}

// --- System endpoints ---

func (b *Backend) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	dir := b.agStoreDir
	if req.Target == "codex" {
		dir = b.cxStoreDir
	}
	if dir != "" {
		_ = os.MkdirAll(dir, 0o755)
		if runtime.GOOS == "windows" {
			_ = exec.Command("explorer.exe", dir).Start()
		}
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleOpenTerminal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target  string `json:"target"`
		Command string `json:"command"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	dir := b.agStoreDir
	cliCmd := strings.TrimSpace(req.Command)
	switch req.Target {
	case "codex":
		dir = b.cxStoreDir
		if cliCmd == "" {
			cliCmd = "codex"
		}
	case "ag":
		dir = b.agStoreDir
		if cliCmd == "" {
			cliCmd = "agy"
		}
	default:
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	if dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}

	b.mu.RLock()
	term := b.prefs.GetDefaultTerminal()
	b.mu.RUnlock()

	if runtime.GOOS == "windows" {
		var cmd *exec.Cmd
		switch strings.ToLower(term) {
		case "cmd":
			args := []string{"/c", "start", "cmd.exe", "/K"}
			if cliCmd != "" {
				args = append(args, cliCmd)
			}
			cmd = exec.Command("cmd.exe", args...)
		case "pwsh":
			pwshBin := "pwsh.exe"
			if p, err := exec.LookPath("pwsh"); err == nil {
				pwshBin = p
			}
			args := []string{"/c", "start", "", pwshBin, "-NoExit"}
			if cliCmd != "" {
				args = append(args, "-Command", cliCmd)
			}
			cmd = exec.Command("cmd.exe", args...)
		case "wt":
			wtArgs := []string{"-d", dir}
			if cliCmd != "" {
				wtArgs = append(wtArgs, "powershell.exe", "-NoExit", "-Command", cliCmd)
			}
			cmd = exec.Command("wt.exe", wtArgs...)
		default:
			args := []string{"/c", "start", "", "powershell.exe", "-NoExit"}
			if cliCmd != "" {
				args = append(args, "-Command", cliCmd)
			}
			cmd = exec.Command("cmd.exe", args...)
		}
		if dir != "" {
			cmd.Dir = dir
		}
		if err := cmd.Start(); err != nil {
			http.Error(w, "Không mở được terminal ("+term+"): "+err.Error(), http.StatusInternalServerError)
			return
		}
		b.appendAppLog("INFO", fmt.Sprintf("Mở terminal %s (target=%s, cmd=%s)", term, req.Target, cliCmd))
	}
	writeJSON(w, map[string]any{"ok": true, "terminal": term, "message": fmt.Sprintf("Đã mở CLI bằng %s", term)})
}

func (b *Backend) handleLaunchApp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"` // ag | codex
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	switch req.Target {
	case "codex":
		if b.cxDesktop != nil {
			ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
			defer cancel()
			if _, err := b.cxDesktop.Start(ctx); err == nil {
				b.appendAppLog("INFO", "Đã khởi chạy Codex Desktop")
				writeJSON(w, map[string]any{"ok": true, "message": "Đã khởi chạy Codex Desktop"})
				return
			}
		}
		// Fallback to Codex CLI via default terminal
		b.launchDefaultTerminal("codex", "codex")
		writeJSON(w, map[string]any{"ok": true, "message": "Chưa tìm thấy Codex Desktop, đã mở Codex CLI"})
		return

	default: // ag
		for _, cand := range paths.AntigravityAppBinaryCandidates() {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				cmd := exec.Command(cand)
				if err := cmd.Start(); err == nil {
					b.appendAppLog("INFO", "Đã khởi chạy Antigravity Desktop: "+cand)
					writeJSON(w, map[string]any{"ok": true, "message": "Đã khởi chạy Antigravity Desktop"})
					return
				}
			}
		}
		// Fallback to agy CLI via default terminal
		b.launchDefaultTerminal("ag", "agy")
		writeJSON(w, map[string]any{"ok": true, "message": "Chưa tìm thấy Antigravity Desktop, đã mở Antigravity CLI"})
	}
}

func (b *Backend) launchDefaultTerminal(target, cliCmd string) {
	dir := b.agStoreDir
	if target == "codex" {
		dir = b.cxStoreDir
	}
	if dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	b.mu.RLock()
	term := b.prefs.GetDefaultTerminal()
	b.mu.RUnlock()
	if runtime.GOOS != "windows" {
		return
	}
	var cmd *exec.Cmd
	switch strings.ToLower(term) {
	case "cmd":
		cmd = exec.Command("cmd.exe", "/c", "start", "cmd.exe", "/K", cliCmd)
	case "pwsh":
		pwshBin := "pwsh.exe"
		if p, err := exec.LookPath("pwsh"); err == nil {
			pwshBin = p
		}
		cmd = exec.Command("cmd.exe", "/c", "start", "", pwshBin, "-NoExit", "-Command", cliCmd)
	case "wt":
		cmd = exec.Command("wt.exe", "-d", dir, "powershell.exe", "-NoExit", "-Command", cliCmd)
	default:
		cmd = exec.Command("cmd.exe", "/c", "start", "", "powershell.exe", "-NoExit", "-Command", cliCmd)
	}
	if dir != "" {
		cmd.Dir = dir
	}
	_ = cmd.Start()
}

func (b *Backend) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if strings.HasPrefix(req.URL, "http://") || strings.HasPrefix(req.URL, "https://") {
		if runtime.GOOS == "windows" {
			_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", req.URL).Start()
		}
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (b *Backend) handleCheckUpdate(w http.ResponseWriter, _ *http.Request) {
	if b.updaterSvc == nil {
		writeJSON(w, map[string]any{"ok": true, "message": "Đang dùng phiên bản mới nhất v" + version.Version})
		return
	}
	ctx, cancel := context.WithTimeout(b.ctx, 8*time.Second)
	defer cancel()
	st, err := b.updaterSvc.CheckNow(ctx)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "message": "Không thể kiểm tra cập nhật: " + err.Error()})
		return
	}
	if st.LatestVersion != "" && st.LatestVersion != version.Version {
		writeJSON(w, map[string]any{"ok": true, "message": "Có bản cập nhật mới: v" + st.LatestVersion})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Đang dùng phiên bản mới nhất v" + version.Version})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
