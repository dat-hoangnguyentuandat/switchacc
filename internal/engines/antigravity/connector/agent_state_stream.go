package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type nativeAgentUpdate struct {
	ConversationID   string  `json:"conversationId"`
	Status           *string `json:"status"`
	ExecutorMetadata *struct {
		ExecutionID       string `json:"executionId"`
		TerminationReason string `json:"terminationReason"`
	} `json:"executorMetadata"`
	MainTrajectoryUpdate *struct {
		LastStepError json.RawMessage `json:"lastStepError"`
		StepsUpdate   *struct {
			TotalLength int `json:"totalLength"`
		} `json:"stepsUpdate"`
	} `json:"mainTrajectoryUpdate"`
	ExecutionStatus json.RawMessage `json:"executionStatus"`
}

func decodeAgentStateStream(r io.Reader, onUpdate func(*AgentStateUpdate) bool) error {
	for {
		frame, err := ReadConnectFrame(r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		// Connect end-of-stream frame has flag bit 0x02 set.
		if frame.Flags&0x02 != 0 {
			return nil
		}
		payload := bytes.TrimSpace(frame.Payload)
		if len(payload) == 0 {
			continue
		}

		var rawUpdate AgentStateUpdate
		var native nativeAgentUpdate
		if err := json.Unmarshal(payload, &native); err != nil {
			return fmt.Errorf("invalid agent state: %w", err)
		}

		rawUpdate.ConversationID = strings.TrimSpace(native.ConversationID)
		if native.Status != nil {
			rawUpdate.Status = strings.TrimPrefix(strings.TrimSpace(*native.Status), "CASCADE_RUN_STATUS_")
		}
		if native.ExecutorMetadata != nil {
			rawUpdate.ExecutionID = strings.TrimSpace(native.ExecutorMetadata.ExecutionID)
			rawUpdate.TerminationReason = strings.TrimPrefix(strings.TrimSpace(native.ExecutorMetadata.TerminationReason), "EXECUTOR_TERMINATION_REASON_")
		}
		if len(native.ExecutionStatus) > 0 && string(native.ExecutionStatus) != "null" {
			var statusStr string
			if err := json.Unmarshal(native.ExecutionStatus, &statusStr); err == nil {
				rawUpdate.ExecutionStatus = strings.TrimSpace(statusStr)
			} else {
				var statusObj map[string]any
				if err := json.Unmarshal(native.ExecutionStatus, &statusObj); err != nil {
					return fmt.Errorf("invalid execution status: %w", err)
				}
				if s, ok := statusObj["status"].(string); ok {
					rawUpdate.ExecutionStatus = strings.TrimSpace(s)
				}
			}
		}
		if native.MainTrajectoryUpdate != nil && len(native.MainTrajectoryUpdate.LastStepError) > 0 && string(native.MainTrajectoryUpdate.LastStepError) != "null" {
			var stepErr StepError
			if err := json.Unmarshal(native.MainTrajectoryUpdate.LastStepError, &stepErr); err != nil {
				return fmt.Errorf("invalid last step error: %w", err)
			}
			rawUpdate.LastStepError = &stepErr
		}
		rawCopy := make([]byte, len(payload))
		copy(rawCopy, payload)
		rawUpdate.Raw = json.RawMessage(rawCopy)

		if onUpdate != nil && !onUpdate(&rawUpdate) {
			return nil
		}
	}
}
