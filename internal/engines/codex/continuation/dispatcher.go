package continuation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
)

type Dispatcher struct {
	client       *ipc.Client
	brokerClient *broker.Client
	openThread   func(context.Context, string) error
}

func NewDispatcher(client *ipc.Client, brokerClient *broker.Client, openThread func(context.Context, string) error) *Dispatcher {
	return &Dispatcher{
		client:       client,
		brokerClient: brokerClient,
		openThread:   openThread,
	}
}

func (d *Dispatcher) Dispatch(ctx context.Context, snap model.SessionSnapshot, onProgress func(model.SwitchProgress)) (model.DispatchReport, error) {
	return DispatchContinuation(ctx, d.client, d.brokerClient, d.openThread, snap, model.RestartInfo{}, onProgress)
}

func (d *Dispatcher) DispatchWithRestart(ctx context.Context, snap model.SessionSnapshot, restartInfo model.RestartInfo, onProgress func(model.SwitchProgress)) (model.DispatchReport, error) {
	return DispatchContinuation(ctx, d.client, d.brokerClient, d.openThread, snap, restartInfo, onProgress)
}

func waitContinuation(ctx context.Context, d time.Duration) error {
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

func DispatchContinuation(
	ctx context.Context,
	client *ipc.Client,
	brokerClient *broker.Client,
	openThread func(context.Context, string) error,
	snap model.SessionSnapshot,
	restartInfo model.RestartInfo,
	onProgress func(model.SwitchProgress),
) (model.DispatchReport, error) {
	report := model.DispatchReport{
		Total:   len(snap.Targets),
		Results: make([]model.SendResult, 0, len(snap.Targets)),
	}
	if len(snap.Targets) == 0 {
		return report, nil
	}

	useBroker := brokerClient != nil && (restartInfo.BrokerAttached || restartInfo.LaunchMethod == "")
	if !useBroker && client == nil {
		msg := "codex-broker not attached (broker_unavailable)"
		if strings.TrimSpace(restartInfo.LaunchMethod) != "" {
			msg = fmt.Sprintf("codex-broker not attached (fallback %s; enable App Execution Alias)", restartInfo.LaunchMethod)
		}
		for _, t := range snap.Targets {
			report.Failed++
			report.Results = append(report.Results, model.SendResult{
				ThreadID: t.ThreadID,
				Outcome:  "send_error",
				Stage:    "connecting",
				Error:    msg,
			})
		}
		return report, errors.New(msg)
	}

	for i, target := range snap.Targets {
		if ctx.Err() != nil {
			report.Cancelled++
			report.Results = append(report.Results, model.SendResult{
				ThreadID: target.ThreadID,
				Outcome:  "cancelled",
				Stage:    "sending",
				Error:    ctx.Err().Error(),
			})
			continue
		}

		if onProgress != nil {
			onProgress(model.SwitchProgress{
				Stage:     "sending",
				ThreadID:  target.ThreadID,
				Total:     report.Total,
				Processed: i,
				Sent:      report.Sent,
				Failed:    report.Failed,
			})
		}

		var res model.SendResult
		if useBroker {
			res = sendTargetViaBroker(ctx, brokerClient, openThread, target)
		} else {
			res = sendTargetLegacyIPC(ctx, client, openThread, target)
		}

		report.Results = append(report.Results, res)
		switch res.Outcome {
		case "sent":
			report.Sent++
		case "skipped":
			report.Skipped++
		case "cancelled":
			report.Cancelled++
		default:
			report.Failed++
		}

		if i+1 < len(snap.Targets) {
			_ = waitContinuation(ctx, 250*time.Millisecond)
		}
	}

	if onProgress != nil {
		onProgress(model.SwitchProgress{
			Stage:     "sending",
			Total:     report.Total,
			Processed: report.Total,
			Sent:      report.Sent,
			Failed:    report.Failed,
		})
	}
	return report, nil
}

func sendTargetViaBroker(
	ctx context.Context,
	brokerClient *broker.Client,
	openThread func(context.Context, string) error,
	target model.SessionTarget,
) model.SendResult {
	if brokerClient == nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "connecting",
			Error:    "missing codex broker client",
		}
	}

	if openThread != nil {
		oCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = openThread(oCtx, target.ThreadID)
		cancel()
	}

	wCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, wErr := brokerClient.WaitThreadLoaded(wCtx, target.ThreadID, 12*time.Second)
	cancel()
	if wErr != nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "opening",
			Error:    wErr.Error(),
		}
	}

	sCtx, sCancel := context.WithTimeout(ctx, 10*time.Second)
	res, err := brokerClient.StartTurn(sCtx, target.ThreadID, target.TurnID, ipc.DefaultContinuationPrompt)
	sCancel()
	if err != nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "writing",
			Error:    err.Error(),
		}
	}
	outcome := strings.ToLower(strings.TrimSpace(res.Outcome))
	if outcome == "skipped" {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "skipped",
			Stage:    "live_guard",
			Error:    strings.TrimSpace(res.Reason),
		}
	}
	if outcome != "sent" && outcome != "ok" && outcome != "started" {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = strings.TrimSpace(res.Reason)
		}
		if msg == "" {
			msg = "broker start_turn failed"
		}
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "writing",
			Error:    msg,
		}
	}
	return model.SendResult{
		ThreadID: target.ThreadID,
		Outcome:  "sent",
		Stage:    "writing",
	}
}

func sendTargetLegacyIPC(
	ctx context.Context,
	client *ipc.Client,
	openThread func(context.Context, string) error,
	target model.SessionTarget,
) model.SendResult {
	if client == nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "connecting",
			Error:    "missing App IPC client",
		}
	}
	sess, err := client.OpenSession(ctx)
	if err != nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "connecting",
			Error:    err.Error(),
		}
	}

	owner, err := sess.DiscoverOwner(ctx, target.ThreadID)
	if err != nil && openThread != nil {
		oCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = openThread(oCtx, target.ThreadID)
		cancel()
		_ = waitContinuation(ctx, 1500*time.Millisecond)
		owner, err = sess.DiscoverOwner(ctx, target.ThreadID)
	}
	if err != nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "routing",
			Error:    err.Error(),
		}
	}

	wCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = sess.SendTurnStart(wCtx, target.ThreadID, owner, ipc.DefaultContinuationPrompt)
	cancel()
	if err != nil {
		return model.SendResult{
			ThreadID: target.ThreadID,
			Outcome:  "send_error",
			Stage:    "writing",
			Error:    err.Error(),
		}
	}
	return model.SendResult{
		ThreadID: target.ThreadID,
		Outcome:  "sent",
		Stage:    "writing",
	}
}
