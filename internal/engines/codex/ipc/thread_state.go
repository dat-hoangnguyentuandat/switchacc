package ipc

import (
	"encoding/json"
	"sort"
	"strings"
)

type activityEvent struct {
	stamp int64
	basis string
}

type ThreadState struct {
	Empty            bool
	activity         []activityEvent
	ThreadID         string
	LatestTurnID     string
	LatestTurnStatus string
	RuntimeType      string
	ActiveFlags      []string
	ResumeState      string
	Waiting          bool
	LatestError      *RawTurnError
	Known            bool
}

func (s ThreadState) ApplyActivity(baseStamp int64, baseBasis string) (int64, string) {
	bestStamp := baseStamp
	bestBasis := baseBasis
	for _, ev := range s.activity {
		if ev.stamp > bestStamp {
			bestStamp = ev.stamp
			bestBasis = ev.basis
		}
	}
	return bestStamp, bestBasis
}

func DecodeThreadState(raw []byte) (ThreadState, error) {
	var conv RawConversationState
	if err := json.Unmarshal(raw, &conv); err != nil {
		return ThreadState{}, err
	}
	st := ThreadState{
		ThreadID:    conv.ID,
		RuntimeType: conv.ThreadRuntimeStatus.Type,
		ResumeState: conv.ResumeState,
		Known:       true,
	}

	flagsMap := make(map[string]struct{})
	for _, f := range conv.ActiveFlags {
		if f != "" {
			flagsMap[f] = struct{}{}
		}
	}
	for _, f := range conv.ThreadRuntimeStatus.ActiveFlags {
		if f != "" {
			flagsMap[f] = struct{}{}
		}
	}
	for f := range flagsMap {
		st.ActiveFlags = append(st.ActiveFlags, f)
	}
	sort.Strings(st.ActiveFlags)

	st.Waiting = hasPendingUserRequest(&conv)

	if turn, ok := latestTurn(&conv); ok {
		st.LatestTurnID = turn.GetID()
		st.LatestTurnStatus = turn.Status
		st.LatestError = turn.Error

		addAct := func(ts int64, basis string) {
			if ts > 0 {
				st.activity = append(st.activity, activityEvent{stamp: ts, basis: basis})
			}
		}
		addAct(turn.TurnStartedAtMS, "turn_event")
		addAct(turn.FinalAssistantStartedAtMS, "turn_event")
		addAct(turn.FirstTurnWorkItemStartedAtMS, "turn_event")
		addAct(turn.StartedAt, "turn_event")
		addAct(turn.CompletedAt, "turn_event")
		for _, ts := range turn.AeonAssistantMessageStartedAtMSByID {
			addAct(ts, "item_event")
		}
		for _, ts := range turn.AgentMessageCompletedAtMSByID {
			addAct(ts, "item_event")
		}
		for _, ts := range turn.CommandExecutionStartedAtMSByID {
			addAct(ts, "item_event")
		}
		for _, item := range turn.Items {
			addAct(item.StartedAtMS, "item_event")
		}
	} else {
		st.Empty = true
	}

	return st, nil
}

func latestTurn(conv *RawConversationState) (RawTurn, bool) {
	if conv == nil {
		return RawTurn{}, false
	}
	if len(conv.Turns) > 0 {
		return conv.Turns[len(conv.Turns)-1], true
	}
	if conv.TurnHistory != nil {
		h := conv.TurnHistory.History
		for i := len(h.Islands) - 1; i >= 0; i-- {
			isl := h.Islands[i]
			for j := len(isl.Entries) - 1; j >= 0; j-- {
				e := isl.Entries[j]
				if t, ok := h.Entities[e.Value]; ok {
					return t, true
				}
				if e.Key != "" {
					if t, ok := h.Entities[e.Key]; ok {
						return t, true
					}
				}
			}
		}
	}
	return RawTurn{}, false
}

func hasPendingUserRequest(conv *RawConversationState) bool {
	if conv == nil {
		return false
	}
	isWaitingFlag := func(f string) bool {
		return f == "waitingOnApproval" || f == "waitingOnUserInput"
	}
	for _, f := range conv.ActiveFlags {
		if isWaitingFlag(f) {
			return true
		}
	}
	for _, f := range conv.ThreadRuntimeStatus.ActiveFlags {
		if isWaitingFlag(f) {
			return true
		}
	}
	isUserMethod := func(m string) bool {
		switch m {
		case "item/commandExecution/requestApproval",
			"item/fileChange/requestApproval",
			"item/permissions/requestApproval",
			"item/tool/requestOptionPicker",
			"item/tool/requestUserInput",
			"mcpServer/elicitation/request":
			return true
		}
		return false
	}
	for _, r := range conv.PendingRequests {
		if !r.Completed && isUserMethod(r.GetMethodOrType()) {
			return true
		}
	}
	for _, r := range conv.Requests {
		if !r.Completed && isUserMethod(r.GetMethodOrType()) {
			return true
		}
	}
	return false
}

func IsQuotaError(err *RawTurnError) bool {
	if err == nil {
		return false
	}
	return IsQuotaErrorCodeOrMessage(err.Code(), err.Message)
}

func IsQuotaErrorCodeOrMessage(code, msg string) bool {
	c := strings.ToLower(strings.TrimSpace(code))
	m := strings.ToLower(strings.TrimSpace(msg))

	for _, needle := range []string{
		"ratelimitexceeded",
		"rate_limit_exceeded",
		"usagelimitexceeded",
		"usage_limit_exceeded",
		"weeklylimitexceeded",
		"weekly_limit_exceeded",
		"too_many_requests",
	} {
		if strings.Contains(c, needle) || strings.Contains(m, needle) {
			return true
		}
	}
	for _, needle := range []string{
		"usage limit",
		"rate limit",
		"quota exceeded",
		"weekly limit",
		"too many requests",
		"429",
	} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}
