// Reconstructed from switchacc.exe (.text 0x140b95620..0x140b9c080)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package updater

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"switchacc/internal/core/version"
)

type Service struct {
	cfg            Config
	client         *Client
	logger         *updaterLogger
	applyMSI       func(ApplyMSIRequest) (string, error)
	applyArchive   func(ApplyArchiveRequest) (string, error)
	prepareArchive func(context.Context, ApplyArchiveRequest) (*PreparedArchive, error)
	commitArchive  func(*PreparedArchive, func()) (string, error)
	detectMode     func(string, string, RegistryLookupFunc) (InstallMode, string)
	targetOS       string
	targetArch     string
	isDevRepo      bool
	mu             sync.RWMutex
	state          State
	prepared       *PreparedArchive
	preparing      atomic.Bool
	checkMu        sync.Mutex
	started        bool
	cancelRun      context.CancelFunc
	wg             sync.WaitGroup
}

func NewService(cfg Config) *Service {
	if strings.TrimSpace(cfg.CurrentVersion) == "" {
		cfg.CurrentVersion = version.Version
	}
	if strings.TrimSpace(cfg.LatestReleaseURL) == "" {
		cfg.LatestReleaseURL = DefaultLatestReleaseURL
	}
	if strings.TrimSpace(cfg.ExecutablePath) == "" {
		if resolved, err := os.Executable(); err == nil {
			cfg.ExecutablePath = resolved
		}
	}
	if strings.TrimSpace(cfg.MSIRegistrySubKey) == "" {
		cfg.MSIRegistrySubKey = DefaultMSIRegistrySubKey
	}
	if cfg.InitialDelay <= 0 {
		cfg.InitialDelay = DefaultInitialDelay
	}
	if cfg.CheckInterval <= 0 {
		cfg.CheckInterval = DefaultCheckInterval
	}
	if cfg.MaxParentWalk <= 0 {
		cfg.MaxParentWalk = DefaultMaxParentWalk
	}
	if cfg.MinMSISize <= 0 {
		cfg.MinMSISize = DefaultMinMSISize
	}
	if cfg.MinArchiveSize <= 0 {
		cfg.MinArchiveSize = DefaultMinArchiveSize
	}
	if cfg.APITimeout <= 0 {
		cfg.APITimeout = DefaultAPITimeout
	}
	if cfg.DownloadTimeout <= 0 {
		cfg.DownloadTimeout = DefaultDownloadTimeout
	}
	if cfg.DownloadIdleTimeout <= 0 {
		cfg.DownloadIdleTimeout = DefaultDownloadIdleTimeout
	}
	if cfg.MaxRetryDelay <= 0 {
		cfg.MaxRetryDelay = DefaultMaxRetryDelay
	}

	var backoffs []time.Duration
	for _, d := range cfg.RetryBackoffs {
		if d > 0 {
			backoffs = append(backoffs, d)
		}
	}
	if len(backoffs) == 0 {
		backoffs = []time.Duration{
			30 * time.Second,
			2 * time.Minute,
			10 * time.Minute,
			30 * time.Minute,
		}
	}
	cfg.RetryBackoffs = backoffs

	mode, installRoot := DetectInstallMode(cfg.ExecutablePath, cfg.MSIRegistrySubKey, cfg.RegistryLookup)
	isDevRepo := !cfg.SkipDevRepoGuard && IsDevRepoExecutable(cfg.ExecutablePath, cfg.MaxParentWalk)

	initialStatus := StatusIdle
	if isDevRepo {
		initialStatus = StatusDisabledDev
	} else if !mode.IsAutoUpdatable() {
		initialStatus = StatusDisabledPortable
	}

	client := NewClientWithConfig(cfg.HTTPClient, cfg.CurrentVersion, cfg.APITimeout, cfg.DownloadTimeout, cfg.DownloadIdleTimeout)
	logger := newUpdaterLogger(cfg, mode, installRoot, isDevRepo)

	applyMSI := cfg.ApplyMSI
	if applyMSI == nil {
		applyMSI = ApplyMSIUpdate
	}
	applyArchive := cfg.ApplyArchive
	if applyArchive == nil {
		applyArchive = ApplyStagedArchive
	}
	prepareArchive := cfg.PrepareArchive
	if prepareArchive == nil {
		prepareArchive = PrepareStagedArchive
	}
	commitArchive := cfg.CommitArchive
	if commitArchive == nil {
		commitArchive = CommitPreparedArchive
	}

	return &Service{
		cfg:            cfg,
		client:         client,
		logger:         logger,
		applyMSI:       applyMSI,
		applyArchive:   applyArchive,
		prepareArchive: prepareArchive,
		commitArchive:  commitArchive,
		detectMode:     DetectInstallMode,
		targetOS:       runtime.GOOS,
		targetArch:     runtime.GOARCH,
		isDevRepo:      isDevRepo,
		state: State{
			Status:         initialStatus,
			Mode:           mode,
			CurrentVersion: cfg.CurrentVersion,
			InstallRoot:    installRoot,
		},
	}
}

func (s *Service) detectInstallMode() (InstallMode, string) {
	fn := s.detectMode
	if fn == nil {
		fn = DetectInstallMode
	}
	return fn(s.cfg.ExecutablePath, s.cfg.MSIRegistrySubKey, s.cfg.RegistryLookup)
}

func (s *Service) resolveTargetPlatform(mode InstallMode) (string, string) {
	targetOS := strings.TrimSpace(s.targetOS)
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	targetArch := strings.TrimSpace(s.targetArch)
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}
	switch mode {
	case InstallModeMSI:
		return "windows", targetArch
	case InstallModeMacArchive:
		return "darwin", targetArch
	case InstallModeLinuxArchive:
		return "linux", targetArch
	default:
		return targetOS, targetArch
	}
}

func (s *Service) State() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *Service) setState(next State) {
	s.mu.Lock()
	s.state = next
	cb := s.cfg.OnStateChange
	s.mu.Unlock()
	if cb != nil {
		cb(next)
	}
}

func (s *Service) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	if s.isDevRepo {
		s.state.Status = StatusDisabledDev
		s.mu.Unlock()
		return
	}
	if !s.state.Mode.IsAutoUpdatable() {
		s.state.Status = StatusDisabledPortable
		s.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancelRun = cancel
	s.started = true
	s.wg.Add(1)
	mode := s.state.Mode
	curVer := s.cfg.CurrentVersion
	interval := s.cfg.CheckInterval
	s.mu.Unlock()

	s.logger.Logf("INFO", "updater service started mode=%s current=%s interval=%s", mode, curVer, interval)
	go s.runLoop(runCtx)
}

func (s *Service) runLoop(ctx context.Context) {
	defer s.wg.Done()

	if !s.cfg.SkipInitialDelay && s.cfg.InitialDelay > 0 {
		timer := time.NewTimer(s.cfg.InitialDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	for {
		if ctx.Err() != nil {
			return
		}
		st, err := s.CheckNow(ctx)
		if ctx.Err() != nil {
			return
		}
		delay := s.cfg.CheckInterval
		if err != nil {
			delay = s.computeNextRetryDelay(st.ConsecutiveFailures, err)
			s.logger.Logf("WARN", "check backoff scheduled failures=%d next_delay=%s", st.ConsecutiveFailures, delay)
		}
		s.recordNextSchedule(time.Now().Add(delay))

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Service) computeNextRetryDelay(consecutiveFailures int, err error) time.Duration {
	idx := consecutiveFailures - 1
	if idx < 0 {
		idx = 0
	}
	backoffs := s.cfg.RetryBackoffs
	var delay time.Duration
	if len(backoffs) == 0 {
		delay = 30 * time.Second
	} else if idx >= len(backoffs) {
		delay = backoffs[len(backoffs)-1]
	} else {
		delay = backoffs[idx]
	}
	if delay > s.cfg.MaxRetryDelay && s.cfg.MaxRetryDelay > 0 {
		delay = s.cfg.MaxRetryDelay
	}
	if !s.cfg.DisableRetryJitter && delay > 0 {
		spread := int64(delay) / 5
		if spread > 0 {
			jitter := time.Duration(rand.Uint64N(uint64(spread*2+1))) - time.Duration(spread)
			delay += jitter
		}
	}

	var httpErr *HTTPStatusError
	if errors.As(err, &httpErr) && httpErr.RetryAfter > 0 {
		retryAfter := httpErr.RetryAfter
		if !s.cfg.DisableRetryJitter {
			retryAfter += time.Duration(rand.Uint64N(uint64(5 * time.Second)))
		}
		if retryAfter > delay {
			delay = retryAfter
		}
	}
	if s.cfg.MaxRetryDelay > 0 && delay > s.cfg.MaxRetryDelay {
		delay = s.cfg.MaxRetryDelay
	}
	if delay <= 0 {
		delay = time.Second
	}
	return delay
}

func (s *Service) recordNextSchedule(nextAt time.Time) {
	s.mu.Lock()
	s.state.NextCheckAt = nextAt
	s.mu.Unlock()
}

func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancelRun
	s.cancelRun = nil
	wasStarted := s.started
	s.started = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if wasStarted {
		s.wg.Wait()
		s.logger.Logf("INFO", "updater service stopped")
	}
}

func (s *Service) CleanupStartup() error {
	return CleanupStartupArtifacts(s.cfg.ExecutablePath, s.cfg.LocalAppDataDir, s.cfg.CurrentVersion)
}

func (s *Service) CheckNow(ctx context.Context) (State, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.checkMu.Lock()
	defer s.checkMu.Unlock()

	prev := s.State()
	if s.isDevRepo {
		next := prev
		next.Status = StatusDisabledDev
		next.Ready = false
		s.setState(next)
		return next, nil
	}

	mode, installRoot := s.detectInstallMode()
	if !mode.IsAutoUpdatable() {
		next := prev
		next.Status = StatusDisabledPortable
		next.Mode = mode
		next.InstallRoot = installRoot
		next.Ready = false
		s.setState(next)
		return next, nil
	}

	checking := prev
	checking.Status = StatusChecking
	checking.Mode = mode
	checking.InstallRoot = installRoot
	checking.CurrentVersion = s.cfg.CurrentVersion
	s.setState(checking)

	failCheck := func(err error) (State, error) {
		keepReady := prev.Ready && strings.TrimSpace(prev.StagedPath) != ""
		s.logger.Logf("WARN", "check error mode=%s keep_ready=%v err=%v", mode, keepReady, err)
		next := prev
		next.Mode = mode
		next.InstallRoot = installRoot
		next.CurrentVersion = s.cfg.CurrentVersion
		next.LastCheckedAt = time.Now()
		next.LastError = err.Error()
		next.ConsecutiveFailures = prev.ConsecutiveFailures + 1
		if keepReady {
			next.Status = StatusReady
			next.Ready = true
		} else {
			next.Status = StatusError
			next.Ready = false
		}
		s.setState(next)
		return next, err
	}

	rel, err := s.client.FetchLatestRelease(ctx, s.cfg.LatestReleaseURL)
	if err != nil {
		return failCheck(err)
	}

	newer, localVer, remoteVer, err := IsRemoteNewer(s.cfg.CurrentVersion, rel.TagName)
	if err != nil {
		s.client.InvalidateReleaseCache()
		return failCheck(err)
	}

	now := time.Now()
	if !newer {
		remoteStr := fmt.Sprintf("%d.%d.%d", remoteVer.Major, remoteVer.Minor, remoteVer.Patch)
		s.logger.Logf("INFO", "check up_to_date mode=%s current=%s remote=%s", mode, localVer.Raw, remoteStr)
		next := State{
			Status:              StatusUpToDate,
			Mode:                mode,
			CurrentVersion:      s.cfg.CurrentVersion,
			LatestVersion:       remoteStr,
			InstallRoot:         installRoot,
			ReleaseURL:          rel.HTMLURL,
			LastCheckedAt:       now,
			Ready:               false,
			ConsecutiveFailures: 0,
		}
		s.setState(next)
		return next, nil
	}

	targetOS, targetArch := s.resolveTargetPlatform(mode)
	remoteStr := fmt.Sprintf("%d.%d.%d", remoteVer.Major, remoteVer.Minor, remoteVer.Patch)
	assetName, err := AssetNameForTarget(remoteStr, targetOS, targetArch)
	if err != nil {
		s.client.InvalidateReleaseCache()
		return failCheck(err)
	}

	checksumsAsset, ok := FindAsset(rel, ChecksumsAssetName)
	if !ok {
		s.client.InvalidateReleaseCache()
		return failCheck(fmt.Errorf("%w: %s", ErrAssetNotFound, ChecksumsAssetName))
	}
	pkgAsset, ok := FindAsset(rel, assetName)
	if !ok {
		s.client.InvalidateReleaseCache()
		return failCheck(fmt.Errorf("%w: %s", ErrAssetNotFound, assetName))
	}

	checksumText, err := s.client.FetchText(ctx, checksumsAsset.BrowserDownloadURL)
	if err != nil {
		s.client.InvalidateReleaseCache()
		return failCheck(err)
	}
	checksums, err := ParseChecksums(checksumText)
	if err != nil {
		s.client.InvalidateReleaseCache()
		return failCheck(err)
	}
	expectedSHA, err := LookupChecksum(checksums, assetName)
	if err != nil {
		s.client.InvalidateReleaseCache()
		return failCheck(err)
	}

	downloading := checking
	downloading.Status = StatusDownloading
	downloading.LatestVersion = remoteStr
	downloading.AssetName = assetName
	downloading.ReleaseURL = rel.HTMLURL
	s.setState(downloading)

	minSize := s.cfg.MinMSISize
	if mode.IsArchiveMode() {
		minSize = s.cfg.MinArchiveSize
	}

	stageRes, err := StageAndVerifyAsset(ctx, s.client, StageRequest{
		Mode:            mode,
		TargetVersion:   remoteStr,
		TargetOS:        targetOS,
		TargetArch:      targetArch,
		ExecutablePath:  s.cfg.ExecutablePath,
		LocalAppDataDir: s.cfg.LocalAppDataDir,
		Asset:           pkgAsset,
		ExpectedSHA256:  expectedSHA,
		MinSize:         minSize,
		OnVerifying: func() {
			verifying := downloading
			verifying.Status = StatusVerifying
			verifying.LatestVersion = remoteStr
			s.setState(verifying)
		},
	})
	if err != nil {
		return failCheck(err)
	}

	s.logger.Logf("INFO", "check ready mode=%s current=%s target=%s asset=%s reused_cache=%v", mode, localVer.Raw, remoteStr, assetName, stageRes.ReusedCache)
	ready := State{
		Status:              StatusReady,
		Mode:                mode,
		CurrentVersion:      s.cfg.CurrentVersion,
		LatestVersion:       remoteStr,
		StagedPath:          stageRes.Paths.StagedPath,
		InstallRoot:         installRoot,
		AssetName:           assetName,
		ReleaseURL:          rel.HTMLURL,
		LastCheckedAt:       time.Now(),
		Ready:               true,
		ConsecutiveFailures: 0,
	}
	s.setState(ready)
	return ready, nil
}

func (s *Service) PrepareUpdate(ctx context.Context, onProgress func(ArchiveProgress)) error {
	st := s.State()
	if !st.Ready || strings.TrimSpace(st.StagedPath) == "" {
		return ErrNotReady
	}
	if !st.Mode.IsArchiveMode() {
		return nil
	}
	if !s.preparing.CompareAndSwap(false, true) {
		return nil
	}
	defer s.preparing.Store(false)

	targetOS, targetArch := s.resolveTargetPlatform(st.Mode)
	stPaths, err := ResolveStagingPathsForTarget(st.Mode, st.LatestVersion, s.cfg.ExecutablePath, s.cfg.LocalAppDataDir, targetOS, targetArch)
	if err != nil {
		s.logger.Logf("ERROR", "prepare resolve paths failed mode=%s target=%s err=%v", st.Mode, st.LatestVersion, err)
		return err
	}

	s.logger.Logf("INFO", "prepare started mode=%s target=%s", st.Mode, st.LatestVersion)
	prepared, err := s.prepareArchive(ctx, ApplyArchiveRequest{
		Mode:           st.Mode,
		TargetVersion:  st.LatestVersion,
		StagedArchive:  st.StagedPath,
		InstallRoot:    st.InstallRoot,
		ExecutablePath: s.cfg.ExecutablePath,
		StagingDir:     stPaths.StagingDir,
		OnProgress:     onProgress,
	})
	if err != nil {
		s.logger.Logf("ERROR", "prepare failed mode=%s target=%s err=%v", st.Mode, st.LatestVersion, err)
		if errors.Is(err, ErrNotReady) || errors.Is(err, ErrManualUpdateRequired) {
			next := s.State()
			next.Status = StatusError
			next.LastError = err.Error()
			next.Ready = false
			s.setState(next)
		}
		return err
	}

	s.mu.Lock()
	oldPrepared := s.prepared
	s.prepared = prepared
	s.mu.Unlock()
	if oldPrepared != nil {
		oldPrepared.Cleanup()
	}

	s.logger.Logf("INFO", "prepare completed mode=%s target=%s", st.Mode, st.LatestVersion)
	return nil
}

func (s *Service) DiscardPrepared() {
	s.mu.Lock()
	old := s.prepared
	s.prepared = nil
	s.mu.Unlock()
	if old != nil {
		old.Cleanup()
	}
}

func (s *Service) Apply(releaseLock func()) (string, error) {
	s.mu.Lock()
	st := s.state
	prepared := s.prepared
	s.prepared = nil
	s.mu.Unlock()

	defer func() {
		if prepared != nil {
			prepared.Cleanup()
		}
	}()

	if !st.Ready || strings.TrimSpace(st.StagedPath) == "" {
		return "", ErrNotReady
	}
	if !st.Mode.IsAutoUpdatable() {
		err := fmt.Errorf("%w: update apply is only supported for MSI and archive installs (got %q)", ErrUnsupportedPlatform, st.Mode)
		s.logger.Logf("ERROR", "apply rejected mode=%s target=%s err=%v", st.Mode, st.LatestVersion, err)
		next := st
		next.Status = StatusError
		next.LastError = err.Error()
		s.setState(next)
		return "", err
	}

	s.logger.Logf("INFO", "apply started mode=%s target=%s", st.Mode, st.LatestVersion)
	applying := st
	applying.Status = StatusApplying
	s.setState(applying)

	targetOS, targetArch := s.resolveTargetPlatform(st.Mode)
	stPaths, err := ResolveStagingPathsForTarget(st.Mode, st.LatestVersion, s.cfg.ExecutablePath, s.cfg.LocalAppDataDir, targetOS, targetArch)
	if err != nil {
		s.logger.Logf("ERROR", "apply rejected mode=%s target=%s err=%v", st.Mode, st.LatestVersion, err)
		next := st
		next.Status = StatusError
		next.LastError = err.Error()
		s.setState(next)
		return "", err
	}

	var result string
	if st.Mode == InstallModeMSI {
		result, err = s.applyMSI(ApplyMSIRequest{
			TargetVersion:   st.LatestVersion,
			StagedMSIPath:   st.StagedPath,
			TempLogPath:     stPaths.TempLogPath,
			InstallRoot:     st.InstallRoot,
			ParentPID:       os.Getpid(),
			RelaunchExePath: s.cfg.ExecutablePath,
			ReleaseLock:     releaseLock,
		})
	} else {
		if prepared != nil && prepared.Mode == st.Mode && prepared.TargetVersion == st.LatestVersion && prepared.StagedArchive == st.StagedPath {
			p := prepared
			prepared = nil
			result, err = s.commitArchive(p, releaseLock)
		} else {
			if prepared != nil {
				prepared.Cleanup()
				prepared = nil
			}
			result, err = s.applyArchive(ApplyArchiveRequest{
				Mode:           st.Mode,
				TargetVersion:  st.LatestVersion,
				StagedArchive:  st.StagedPath,
				InstallRoot:    st.InstallRoot,
				ExecutablePath: s.cfg.ExecutablePath,
				StagingDir:     stPaths.StagingDir,
				ReleaseLock:    releaseLock,
			})
		}
	}

	if err != nil {
		s.logger.Logf("ERROR", "apply failed mode=%s target=%s err=%v", st.Mode, st.LatestVersion, err)
		next := st
		next.Status = StatusError
		next.LastError = err.Error()
		if errors.Is(err, ErrNotReady) || errors.Is(err, ErrManualUpdateRequired) {
			next.Ready = false
		}
		s.setState(next)
		return "", err
	}

	s.logger.Logf("INFO", "apply dispatched mode=%s target=%s", st.Mode, st.LatestVersion)
	return result, nil
}
