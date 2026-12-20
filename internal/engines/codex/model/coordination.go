package model

import (
	"errors"
	"sync"
)

var (
	ErrOperationInProgress = errors.New("Codex operation in progress")
	ErrRecoveryRequired    = errors.New("Codex recovery required")
)

// Coordinator serializes mutating Codex operations and tracks recovery state.
type Coordinator struct {
	sync.Mutex
	AttemptID        string
	RecoveryRequired bool
}

// Check verifies that no conflicting operation or pending recovery blocks attemptID.
func (c *Coordinator) Check(attemptID string) error {
	if c.RecoveryRequired {
		return ErrRecoveryRequired
	}
	if c.AttemptID != "" && c.AttemptID != attemptID {
		return ErrOperationInProgress
	}
	return nil
}
