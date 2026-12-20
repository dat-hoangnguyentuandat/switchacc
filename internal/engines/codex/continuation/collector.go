package continuation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"switchacc/internal/engines/codex/broker"
	"switchacc/internal/engines/codex/ipc"
	"switchacc/internal/engines/codex/model"
)

const defaultCaptureWindowMS = int64(30 * 60 * 1000) // 30 minutes

type Collector struct {
	paths        model.DesktopPaths
	client       *ipc.Client
	brokerClient *broker.Client
}

func NewCollector(paths model.DesktopPaths, client *ipc.Client, brokerClient *broker.Client) *Collector {
	return &Collector{
		paths:        paths,
		client:       client,
		brokerClient: brokerClient,
	}
}

func (c *Collector) Capture(ctx context.Context, req model.CaptureRequest) (model.SessionSnapshot, error) {
	return CollectPreStopAffectedChatsWithBroker(ctx, c.paths, c.client, c.brokerClient, req)
}

func isEndpointAbsentError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "codex ipc unix socket not found") ||
		strings.Contains(msg, "the system cannot find the file specified") ||
		strings.Contains(msg, "no such file or directory")
}

func CollectPreStopAffectedChatsWithBroker(
	ctx context.Context,
	paths model.DesktopPaths,
	client *ipc.Client,
	brokerClient *broker.Client,
	req model.CaptureRequest,
) (model.SessionSnapshot, error) {
	if req.CapturedAtMS <= 0 {
		return model.SessionSnapshot{}, errors.New("invalid capture timestamp")
	}
	windowStart := req.CapturedAtMS - defaultCaptureWindowMS
	snap := model.SessionSnapshot{
		CapturedAtMS:  req.CapturedAtMS,
		WindowStartMS: windowStart,
	}

	var candidates []model.SessionCandidate
	if paths.CatalogDBPath != "" && paths.HistoryDBPath != "" {
		if _, err := os.Stat(paths.CatalogDBPath); err == nil {
			if _, err := os.Stat(paths.HistoryDBPath); err == nil {
				cands, err := ipc.ReadSessionCandidates(ctx, paths.CatalogDBPath, paths.HistoryDBPath)
				if err != nil {
					return snap, err
				}
				candidates = cands
			}
		}
	}

	hintMap := make(map[string]model.SessionHint, len(req.QuotaHints))
	for _, h := range req.QuotaHints {
		tid := strings.TrimSpace(h.ThreadID)
		if tid != "" {
			hintMap[tid] = h
		}
	}

	candByID := make(map[string]*model.SessionCandidate, len(candidates))
	threadIDs := make([]string, 0, len(candidates)+len(hintMap))
	for i := range candidates {
		c := &candidates[i]
		tid := strings.TrimSpace(c.ThreadID)
		if tid == "" {
			continue
		}
		candByID[tid] = c
		threadIDs = append(threadIDs, tid)
	}
	for tid, h := range hintMap {
		if _, ok := candByID[tid]; !ok {
			c := &model.SessionCandidate{
				ThreadID:      tid,
				LatestTurnID:  h.TurnID,
				LastEventAtMS: req.CapturedAtMS,
				ActivityBasis: "quota_hint",
			}
			candByID[tid] = c
			threadIDs = append(threadIDs, tid)
		}
	}
	sort.Strings(threadIDs)

	if len(threadIDs) == 0 {
		return snap, nil
	}

	var brokerStates map[string]broker.LiveThreadState
	if req.DesktopRunning && brokerClient != nil {
		if sr, err := brokerClient.SnapshotThreads(ctx, threadIDs); err == nil && len(sr.Threads) > 0 {
			brokerStates = sr.Threads
		}
	}

	var ipcSess *ipc.Session
	if req.DesktopRunning && len(brokerStates) == 0 && client != nil {
		if s, err := client.OpenSession(ctx); err == nil {
			ipcSess = s
		} else if !isEndpointAbsentError(err) {
			// Best-effort fallback to sqlite/writer-lock
			_ = err
		}
	}

	for _, tid := range threadIDs {
		cand := candByID[tid]
		turnID := cand.LatestTurnID
		status := strings.ToLower(strings.TrimSpace(cand.LatestTurnStatus))
		lastAct := cand.LastEventAtMS
		basis := cand.ActivityBasis

		var rawErr *ipc.RawTurnError
		if len(cand.LatestError) > 0 {
			var parsed ipc.RawTurnError
			if json.Unmarshal(cand.LatestError, &parsed) == nil {
				rawErr = &parsed
			}
		}

		// Enrich from broker snapshot if available
		var waiting bool
		if brokerStates != nil {
			if bs, ok := brokerStates[tid]; ok {
				if bs.IsWaitingForUser() {
					waiting = true
				}
				if bs.LatestTurnID != "" {
					turnID = bs.LatestTurnID
				}
				if bs.LatestTurnStatus != "" {
					status = strings.ToLower(strings.TrimSpace(bs.LatestTurnStatus))
				}
				if bs.LastEventAtMS > lastAct {
					lastAct = bs.LastEventAtMS
					basis = "broker_event"
				}
			}
		} else if ipcSess != nil {
			if owner, err := ipcSess.DiscoverOwner(ctx, tid); err == nil && owner != "" {
				if ts, err := ipcSess.ReadThreadState(ctx, tid, owner); err == nil && ts.Known {
					if ts.Waiting {
						waiting = true
					}
					if ts.LatestTurnID != "" {
						turnID = ts.LatestTurnID
					}
					if ts.LatestTurnStatus != "" {
						status = strings.ToLower(strings.TrimSpace(ts.LatestTurnStatus))
					}
					if ts.LatestError != nil {
						rawErr = ts.LatestError
					}
					lastAct, basis = ts.ApplyActivity(lastAct, basis)
				}
			}
		}

		if waiting {
			continue
		}

		reason := ""
		if _, hasHint := hintMap[tid]; hasHint {
			reason = "quota_hint"
		} else if ipc.IsQuotaError(rawErr) {
			reason = "quota_error"
		} else if status == "inprogress" || status == "running" || status == "active" {
			reason = "running"
		} else if paths.CodexHome != "" && broker.IsThreadWriterLocked(paths.CodexHome, tid) {
			reason = "writer_lock"
		} else if !req.DesktopRunning && status != "" && status != "completed" && status != "failed" && lastAct >= windowStart {
			reason = "unfinished_offline"
		}

		if reason == "" {
			continue
		}
		if lastAct < windowStart && reason != "quota_hint" && reason != "writer_lock" && reason != "running" {
			continue
		}

		snap.Targets = append(snap.Targets, model.SessionTarget{
			ThreadID:         tid,
			TurnID:           turnID,
			LastActivityAtMS: lastAct,
			ActivityBasis:    basis,
			Reason:           reason,
		})
	}

	sort.Slice(snap.Targets, func(i, j int) bool {
		if snap.Targets[i].LastActivityAtMS != snap.Targets[j].LastActivityAtMS {
			return snap.Targets[i].LastActivityAtMS > snap.Targets[j].LastActivityAtMS
		}
		return snap.Targets[i].ThreadID < snap.Targets[j].ThreadID
	})

	_ = fmt.Sprintf // keep fmt available if needed
	return snap, nil
}
