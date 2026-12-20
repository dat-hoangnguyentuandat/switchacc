package switching

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
	"switchacc/internal/engines/codex/reloader"
	"switchacc/internal/platform/proc"
)

type CredentialReloader interface {
	PrepareSwitch(ctx context.Context, targetEmail string) (model.PreparedTarget, error)
	SwitchCredentials(ctx context.Context, target model.PreparedTarget, snapshot model.SessionSnapshot) (model.CredentialSwitchResult, error)
}

type Gate interface {
	TryExecute(fn func(bool) error) (bool, error)
}

type PromptDispatcher interface {
	Dispatch(ctx context.Context, snap model.SessionSnapshot, onProgress func(model.SwitchProgress)) (model.DispatchReport, error)
}

type RestartAwareDispatcher interface {
	DispatchWithRestart(ctx context.Context, snap model.SessionSnapshot, restartInfo model.RestartInfo, onProgress func(model.SwitchProgress)) (model.DispatchReport, error)
}

type RuntimeConnection interface {
	ResetConnection() error
}

type SessionCollector interface {
	Capture(ctx context.Context, req model.CaptureRequest) (model.SessionSnapshot, error)
}

type Config struct {
	AppContext       context.Context
	Gate             Gate
	Reloader         CredentialReloader
	Collector        SessionCollector
	Dispatcher       PromptDispatcher
	Runtime          RuntimeConnection
	Broker           *broker.Client
	Desktop          reloader.VerifiedDesktop
	Now              func() time.Time
	Wait             func(context.Context, time.Duration) error
	IsPIDAlive       func(int) bool
	LegacyIPCProbeFn func(context.Context) bool
	OnProgress       func(model.SwitchProgress)
}

type Service struct {
	cfg      Config
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	closed   bool
	wg       sync.WaitGroup
	busy     atomic.Bool
	sequence atomic.Uint64
}

func NewService(cfg Config) (*Service, error) {
	if cfg.Reloader == nil {
		return nil, errors.New("missing switch service dependency")
	}
	parent := cfg.AppContext
	if parent == nil {
		parent = context.Background()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Wait == nil {
		cfg.Wait = wait
	}
	if cfg.IsPIDAlive == nil {
		cfg.IsPIDAlive = proc.IsAlive
	}
	if cfg.LegacyIPCProbeFn == nil {
		cfg.LegacyIPCProbeFn = probeLegacyCodexIPC
	}
	ctx, cancel := context.WithCancel(parent)
	return &Service{
		cfg:    cfg,
		ctx:    ctx,
		cancel: cancel,
	}, nil
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) IsBusy() bool {
	return s.busy.Load()
}

func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func probeLegacyCodexIPC(ctx context.Context) bool {
	pCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := ipc.DialPipe()
		if err == nil && conn != nil {
			reqID := uuid.NewString()
			frame := fmt.Sprintf(`{"type":"request","requestId":"%s","sourceClientId":"initializing-client","method":"initialize","params":{"clientType":"cli"}}`, reqID)
			if ipc.WriteFrameContext(pCtx, conn, []byte(frame)) == nil {
				if resp, err := ipc.ReadFrameContext(pCtx, conn); err == nil {
					var m map[string]any
					if json.Unmarshal(resp, &m) == nil {
						_ = conn.Close()
						return true
					}
				}
			}
			_ = conn.Close()
		}
		if err != nil && !strings.Contains(strings.ToLower(err.Error()), "busy") {
			if time.Since(deadline.Add(-3*time.Second)) > time.Second {
				return false
			}
		}
		t := time.NewTimer(200 * time.Millisecond)
		select {
		case <-t.C:
		case <-pCtx.Done():
			t.Stop()
			return false
		}
	}
	return false
}

func validateRestartInfo(desktopRunning bool, info model.RestartInfo) error {
	if desktopRunning {
		if info.Mode == "" || info.Mode == model.RestartModeNone {
			return errors.New("missing desktop restart mode")
		}
		if info.PID <= 0 {
			return errors.New("missing restarted desktop PID")
		}
		if info.IssuedAt.IsZero() {
			return errors.New("missing desktop restart timestamp")
		}
		return nil
	}
	if info.Mode != "" && info.Mode != model.RestartModeNone && info.IssuedAt.IsZero() {
		return errors.New("missing CLI restart timestamp")
	}
	return nil
}

func (s *Service) waitAndVerifyRuntime(ctx context.Context, expectedEmail string, restart model.RestartInfo, emit func(stage, email string)) (string, error) {
	var brokerWarn string
	if s.cfg.Broker != nil && restart.BrokerAttached {
		_, _, err := s.cfg.Broker.WaitReadyAndVerifyAccount(ctx, expectedEmail, 15*time.Second, func() (bool, int) {
			if restart.PID <= 0 {
				return true, 0
			}
			return s.cfg.IsPIDAlive(restart.PID), restart.PID
		})
		if err == nil {
			return "", nil
		}
		if errors.Is(err, broker.ErrAccountMismatch) {
			return "", &model.SwitchError{
				Scope:       "system",
				Code:        "identity_verify_failed",
				Stage:       "settling",
				TargetEmail: expectedEmail,
				Cause:       err,
			}
		}
		if errors.Is(err, broker.ErrDesktopExitedEarly) {
			return "", &model.SwitchError{
				Scope:       "system",
				Code:        "runtime_verify_failed",
				Stage:       "settling",
				TargetEmail: expectedEmail,
				Cause:       err,
			}
		}
		brokerWarn = fmt.Sprintf("codex-broker not attached (%s)", err.Error())
		if emit != nil {
			emit("fallback", expectedEmail)
		}
	} else if emit != nil {
		emit("fallback", expectedEmail)
	}

	warn := restart.BrokerWarning
	if brokerWarn != "" {
		warn = brokerWarn
	}

	if s.cfg.Desktop != nil && restart.PID > 0 {
		ok, err := s.cfg.Desktop.VerifyIdentity(ctx, restart.PID, expectedEmail)
		if err == nil && ok {
			return warn, nil
		}
		if errors.Is(err, broker.ErrAccountMismatch) {
			return warn, &model.SwitchError{
				Scope:       "system",
				Code:        "identity_verify_failed",
				Stage:       "settling",
				TargetEmail: expectedEmail,
				Cause:       err,
			}
		}
		if s.cfg.LegacyIPCProbeFn != nil && s.cfg.LegacyIPCProbeFn(ctx) {
			return warn, nil
		}
		cause := err
		if cause == nil {
			cause = errors.New("desktop identity verification failed")
		}
		return warn, &model.SwitchError{
			Scope:       "system",
			Code:        "identity_verify_failed",
			Stage:       "settling",
			TargetEmail: expectedEmail,
			Cause:       cause,
		}
	}

	if s.cfg.LegacyIPCProbeFn != nil {
		if s.cfg.LegacyIPCProbeFn(ctx) {
			return warn, nil
		}
		return warn, &model.SwitchError{
			Scope:       "system",
			Code:        "runtime_verify_failed",
			Stage:       "settling",
			TargetEmail: expectedEmail,
			Cause:       errors.New("legacy codex IPC probe failed"),
		}
	}
	return warn, nil
}

func (s *Service) Run(ctx context.Context, req model.SwitchRequest) (model.SwitchResult, error) {
	if ctx != nil && ctx.Err() != nil {
		return model.SwitchResult{}, &model.SwitchError{
			Scope: "admission",
			Code:  "caller_cancelled",
			Stage: "cancelled",
			Cause: ctx.Err(),
		}
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return model.SwitchResult{}, &model.SwitchError{
			Scope: "admission",
			Code:  "closed",
			Stage: "cancelled",
		}
	}
	if !s.busy.CompareAndSwap(false, true) {
		s.mu.Unlock()
		return model.SwitchResult{}, &model.SwitchError{
			Scope: "admission",
			Code:  "busy",
			Stage: "switching",
			Cause: errors.New("Codex switch already in progress"),
		}
	}
	s.wg.Add(1)
	s.mu.Unlock()

	defer func() {
		s.busy.Store(false)
		s.wg.Done()
	}()

	seq := s.sequence.Add(1)
	opID := fmt.Sprintf("%d-%d", s.cfg.Now().UnixMilli(), seq)

	var result model.SwitchResult
	var runErr error

	execFn := func(_ bool) error {
		result, runErr = s.runLocked(ctx, opID, req)
		return runErr
	}

	if s.cfg.Gate != nil {
		acquired, gErr := s.cfg.Gate.TryExecute(execFn)
		if !acquired {
			return model.SwitchResult{}, &model.SwitchError{
				Scope: "admission",
				Code:  "gate_unavailable",
				Stage: "switching",
				Cause: gErr,
			}
		}
		return result, runErr
	}

	_ = execFn(true)
	return result, runErr
}

func (s *Service) runLocked(ctx context.Context, opID string, req model.SwitchRequest) (model.SwitchResult, error) {
	emit := func(stage, email string) {
		if s.cfg.OnProgress != nil {
			s.cfg.OnProgress(model.SwitchProgress{
				OperationID: opID,
				Stage:       stage,
				TargetEmail: email,
			})
		}
	}

	if len(req.CandidateEmails) == 0 {
		return model.SwitchResult{OperationID: opID}, &model.SwitchError{
			Scope: "target",
			Code:  "no_candidates",
			Stage: "preparing",
		}
	}

	var prepared model.PreparedTarget
	var rejections []model.CandidateRejection
	found := false

	for _, email := range req.CandidateEmails {
		emit("preparing", email)
		pt, err := s.cfg.Reloader.PrepareSwitch(ctx, email)
		if err != nil {
			var se *model.SwitchError
			if errors.As(err, &se) && se.Scope == "target" {
				rejections = append(rejections, model.CandidateRejection{
					Email:   email,
					Code:    se.Code,
					Message: se.Error(),
				})
				continue
			}
			return model.SwitchResult{OperationID: opID}, err
		}
		prepared = pt
		found = true
		break
	}

	if !found {
		return model.SwitchResult{OperationID: opID}, &model.SwitchError{
			Scope:      "target",
			Code:       "no_candidates",
			Stage:      "preparing",
			Rejections: rejections,
		}
	}

	res := model.SwitchResult{
		OperationID: opID,
		TargetEmail: prepared.Email,
		Noop:        prepared.Noop,
	}

	if prepared.Noop {
		return res, nil
	}

	var snap model.SessionSnapshot
	if s.cfg.Collector != nil {
		emit("collecting", prepared.Email)
		captured, err := s.cfg.Collector.Capture(ctx, model.CaptureRequest{
			CapturedAtMS:   s.cfg.Now().UnixMilli(),
			DesktopRunning: prepared.DesktopRunning,
			QuotaHints:     req.QuotaHints,
		})
		if err != nil {
			return res, &model.SwitchError{
				Scope:       "system",
				Code:        "capture_failed",
				Stage:       "collecting",
				TargetEmail: prepared.Email,
				Cause:       err,
			}
		}
		snap = captured
		res.Snapshot = &snap
	}

	emit("switching", prepared.Email)
	credRes, err := s.cfg.Reloader.SwitchCredentials(ctx, prepared, snap)
	if err != nil {
		return res, err
	}
	res.Noop = credRes.Noop
	res.CredentialInstalled = credRes.CredentialInstalled
	res.BrokerWarning = credRes.Restart.BrokerWarning

	if s.cfg.Runtime != nil {
		if rErr := s.cfg.Runtime.ResetConnection(); rErr != nil {
			return res, &model.SwitchError{
				Scope:       "system",
				Code:        "ipc_reset_failed",
				Stage:       "switching",
				TargetEmail: prepared.Email,
				Cause:       rErr,
			}
		}
	}
	if s.cfg.Broker != nil {
		s.cfg.Broker.ResetConnection()
	}

	if credRes.CredentialInstalled && !credRes.Noop {
		if err := validateRestartInfo(prepared.DesktopRunning, credRes.Restart); err != nil {
			return res, &model.SwitchError{
				Scope:       "system",
				Code:        "invalid_restart",
				Stage:       "settling",
				TargetEmail: prepared.Email,
				Cause:       err,
			}
		}
	}

	if prepared.DesktopRunning && credRes.CredentialInstalled {
		emit("settling", prepared.Email)
		warn, vErr := s.waitAndVerifyRuntime(ctx, prepared.Email, credRes.Restart, emit)
		if warn != "" && res.BrokerWarning == "" {
			res.BrokerWarning = warn
		}
		if vErr != nil {
			var se *model.SwitchError
			if errors.As(vErr, &se) {
				return res, se
			}
			return res, &model.SwitchError{
				Scope:       "system",
				Code:        "runtime_verify_failed",
				Stage:       "settling",
				TargetEmail: prepared.Email,
				Cause:       vErr,
			}
		}

		if s.cfg.Dispatcher != nil && len(snap.Targets) > 0 {
			emit("sending", prepared.Email)
			var dispReport model.DispatchReport
			if rad, ok := s.cfg.Dispatcher.(RestartAwareDispatcher); ok {
				dispReport, _ = rad.DispatchWithRestart(ctx, snap, credRes.Restart, s.cfg.OnProgress)
			} else {
				dispReport, _ = s.cfg.Dispatcher.Dispatch(ctx, snap, s.cfg.OnProgress)
			}
			res.Dispatch = dispReport
		}
	}

	return res, nil
}
