package ipc

import (
	"encoding/json"
	"strings"
)

type ChatTurnRef struct {
	ThreadID string `json:"thread_id"`
	TurnID   string `json:"turn_id"`
	Delivery string `json:"delivery,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type FollowingParams struct {
	HostID         string `json:"hostId"`
	ConversationID string `json:"conversationId"`
	Following      bool   `json:"following"`
}

type IncompleteTurn struct {
	ThreadID    string `json:"thread_id"`
	TurnID      string `json:"turn_id"`
	Status      string `json:"status"`
	ErrorJSON   string `json:"error_json,omitempty"`
	StartedAt   int64  `json:"started_at"`
	CompletedAt int64  `json:"completed_at,omitempty"`
}

type InitializeParams struct {
	ClientType string `json:"clientType"`
}

type InitializeResult struct {
	ClientID string `json:"clientId"`
}

type IpcRequestEnvelope struct {
	Type           string `json:"type"`
	RequestID      string `json:"requestId,omitempty"`
	SourceClientID string `json:"sourceClientId"`
	TargetClientID string `json:"targetClientId,omitempty"`
	Version        int    `json:"version,omitempty"`
	Method         string `json:"method"`
	Params         any    `json:"params"`
	TimeoutMs      int    `json:"timeoutMs,omitempty"`
}

type IpcResponseEnvelope struct {
	Type              string          `json:"type"`
	RequestID         string          `json:"requestId"`
	ResultType        string          `json:"resultType"`
	Method            string          `json:"method,omitempty"`
	HandledByClientID string          `json:"handledByClientId,omitempty"`
	Result            json.RawMessage `json:"result,omitempty"`
	Error             string          `json:"error,omitempty"`
}

type LatestTurnError struct {
	Message   string `json:"message"`
	ErrorInfo string `json:"errorInfo"`
	WillRetry bool   `json:"willRetry"`
}

type RawBoundary struct {
	Status string `json:"status"`
}

type RawRuntimeStatus struct {
	Type        string   `json:"type"`
	ActiveFlags []string `json:"activeFlags,omitempty"`
}

type RawPendingRequest struct {
	ID        string `json:"id,omitempty"`
	Type      string `json:"type,omitempty"`
	Method    string `json:"method,omitempty"`
	Completed bool   `json:"completed,omitempty"`
	TurnID    string `json:"turnId,omitempty"`
}

func (r RawPendingRequest) GetMethodOrType() string {
	if m := strings.TrimSpace(r.Method); m != "" {
		return m
	}
	return strings.TrimSpace(r.Type)
}

type RawDesktopRequestParam struct {
	TurnID string `json:"turnId,omitempty"`
}

type RawDesktopRequest struct {
	ID        string                 `json:"id,omitempty"`
	Type      string                 `json:"type,omitempty"`
	Method    string                 `json:"method,omitempty"`
	Completed bool                   `json:"completed,omitempty"`
	Params    RawDesktopRequestParam `json:"params,omitempty"`
}

func (r RawDesktopRequest) GetTurnID() string {
	return r.Params.TurnID
}

func (r RawDesktopRequest) GetMethodOrType() string {
	if m := strings.TrimSpace(r.Method); m != "" {
		return m
	}
	return strings.TrimSpace(r.Type)
}

type RawEntry struct {
	Key   string `json:"key,omitempty"`
	Value string `json:"value"`
}

type RawIsland struct {
	NewerBoundary RawBoundary `json:"newerBoundary"`
	Entries       []RawEntry  `json:"entries"`
}

type RawTurnError struct {
	CodexErrorInfo json.RawMessage `json:"codexErrorInfo,omitempty"`
	ErrorInfo      string          `json:"errorInfo,omitempty"`
	Message        string          `json:"message,omitempty"`
	WillRetry      bool            `json:"willRetry,omitempty"`
}

func (e *RawTurnError) Code() string {
	if e == nil {
		return ""
	}
	if len(e.CodexErrorInfo) > 0 {
		var s string
		if json.Unmarshal(e.CodexErrorInfo, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		var obj map[string]any
		if json.Unmarshal(e.CodexErrorInfo, &obj) == nil {
			for k := range obj {
				if strings.TrimSpace(k) != "" {
					return strings.TrimSpace(k)
				}
			}
		}
	}
	return strings.TrimSpace(e.ErrorInfo)
}

type RawTurnItem struct {
	ID          string          `json:"id,omitempty"`
	StartedAtMS int64           `json:"startedAtMs,omitempty"`
	Type        string          `json:"type"`
	ErrorInfo   json.RawMessage `json:"errorInfo,omitempty"`
	WillRetry   bool            `json:"willRetry,omitempty"`
}

type RawTurn struct {
	TurnStartedAtMS                     int64            `json:"turnStartedAtMs,omitempty"`
	FinalAssistantStartedAtMS           int64            `json:"finalAssistantStartedAtMs,omitempty"`
	FirstTurnWorkItemStartedAtMS        int64            `json:"firstTurnWorkItemStartedAtMs,omitempty"`
	AeonAssistantMessageStartedAtMSByID map[string]int64 `json:"aeonAssistantMessageStartedAtMsById,omitempty"`
	AgentMessageCompletedAtMSByID       map[string]int64 `json:"agentMessageCompletedAtMsById,omitempty"`
	CommandExecutionStartedAtMSByID     map[string]int64 `json:"commandExecutionStartedAtMsById,omitempty"`
	StartedAt                           int64            `json:"startedAt,omitempty"`
	CompletedAt                         int64            `json:"completedAt,omitempty"`
	ID                                  string           `json:"id"`
	TurnID                              string           `json:"turnId,omitempty"`
	Status                              string           `json:"status"`
	Error                               *RawTurnError    `json:"error,omitempty"`
	Items                               []RawTurnItem    `json:"items,omitempty"`
}

func (t RawTurn) GetID() string {
	if t.ID != "" {
		return t.ID
	}
	return t.TurnID
}

type RawHistoryData struct {
	IsComplete bool               `json:"isComplete,omitempty"`
	Islands    []RawIsland        `json:"islands"`
	Entities   map[string]RawTurn `json:"entitiesByKey"`
}

type RawTurnHistory struct {
	Kind    string         `json:"kind"`
	History RawHistoryData `json:"history"`
}

type RawConversationState struct {
	ID                  string              `json:"id"`
	ThreadRuntimeStatus RawRuntimeStatus    `json:"threadRuntimeStatus"`
	ResumeState         string              `json:"resumeState"`
	ActiveFlags         []string            `json:"activeFlags"`
	PendingRequests     []RawPendingRequest `json:"pendingRequests,omitempty"`
	Requests            []RawDesktopRequest `json:"requests,omitempty"`
	Turns               []RawTurn           `json:"turns,omitempty"`
	TurnHistory         *RawTurnHistory     `json:"turnHistory,omitempty"`
}

type StreamChange struct {
	Type              string               `json:"type"`
	ConversationState RawConversationState `json:"conversationState,omitempty"`
}

type StreamStatePayloadParams struct {
	ConversationID string       `json:"conversationId"`
	Change         StreamChange `json:"change"`
}

type ThreadStreamStateEnvelope struct {
	Type           string                   `json:"type"`
	Method         string                   `json:"method"`
	Version        int                      `json:"version"`
	SourceClientID string                   `json:"sourceClientId,omitempty"`
	Params         StreamStatePayloadParams `json:"params"`
}

type ThreadOwnerDiscoveryParams struct {
	HostID         string `json:"hostId"`
	ConversationID string `json:"conversationId"`
}

type TurnInput struct {
	Type         string   `json:"type"`
	Text         string   `json:"text"`
	TextElements []string `json:"text_elements"`
}

type TurnRequest struct {
	ThreadID string      `json:"threadId"`
	Input    []TurnInput `json:"input"`
}

type TurnStart struct {
	Request TurnRequest    `json:"request"`
	Context map[string]any `json:"context"`
}

type TurnStartParams struct {
	ConversationID string    `json:"conversationId"`
	TurnStart      TurnStart `json:"turnStart"`
}
