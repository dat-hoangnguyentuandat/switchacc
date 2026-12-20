package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const DefaultContinuationPrompt = "Continue from where you left off"

type Session struct {
	client     *Client
	connection *Connection
	clientID   string
}

func (s *Session) ClientID() string {
	if s == nil {
		return ""
	}
	return s.clientID
}

func (s *Session) DiscoverOwner(ctx context.Context, threadID string) (string, error) {
	if s == nil || s.connection == nil {
		return "", errors.New("ipc session not initialized")
	}
	resp, err := s.connection.request(ctx, IpcRequestEnvelope{
		Type:           "request",
		RequestID:      uuid.NewString(),
		SourceClientID: s.clientID,
		Version:        1,
		Method:         "thread-owner-discovery",
		Params: ThreadOwnerDiscoveryParams{
			HostID:         "local",
			ConversationID: threadID,
		},
		TimeoutMs: 5000,
	}, 5*time.Second)
	if err != nil {
		return "", fmt.Errorf("owner discovery failed: %w", err)
	}
	if resp.Error != "" {
		return "", fmt.Errorf("owner discovery failed: %s", resp.Error)
	}
	if resp.HandledByClientID == "" {
		return "", errors.New("no thread owner")
	}
	return resp.HandledByClientID, nil
}

func (s *Session) ReadThreadState(ctx context.Context, threadID, ownerClientID string) (ThreadState, error) {
	if s == nil || s.connection == nil {
		return ThreadState{}, errors.New("ipc session not initialized")
	}
	ch, cleanup, err := s.connection.register(true, threadID)
	if err != nil {
		return ThreadState{}, err
	}
	defer cleanup()

	sendFollowing := func(following bool) error {
		wCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		return s.connection.write(wCtx, IpcRequestEnvelope{
			Type:           "broadcast",
			SourceClientID: s.clientID,
			TargetClientID: ownerClientID,
			Version:        1,
			Method:         "thread-follower-following-changed",
			Params: FollowingParams{
				HostID:         "local",
				ConversationID: threadID,
				Following:      following,
			},
		})
	}

	if err := sendFollowing(true); err != nil {
		return ThreadState{}, err
	}
	defer func() {
		unsubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.connection.write(unsubCtx, IpcRequestEnvelope{
			Type:           "broadcast",
			SourceClientID: s.clientID,
			TargetClientID: ownerClientID,
			Version:        1,
			Method:         "thread-follower-following-changed",
			Params: FollowingParams{
				HostID:         "local",
				ConversationID: threadID,
				Following:      false,
			},
		})
	}()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case res := <-ch:
		if res.err != nil {
			return ThreadState{}, res.err
		}
		var env ThreadStreamStateEnvelope
		if err := json.Unmarshal(res.data, &env); err != nil {
			return ThreadState{}, err
		}
		rawState, err := json.Marshal(env.Params.Change.ConversationState)
		if err != nil {
			return ThreadState{}, err
		}
		return DecodeThreadState(rawState)
	case <-s.connection.done:
		return ThreadState{}, s.connection.connectionError()
	case <-ctx.Done():
		return ThreadState{}, ctx.Err()
	case <-timer.C:
		return ThreadState{}, context.DeadlineExceeded
	}
}

func (s *Session) SendTurnStart(ctx context.Context, threadID, ownerClientID, prompt string) error {
	if s == nil || s.connection == nil {
		return errors.New("ipc session not initialized")
	}
	return s.connection.write(ctx, IpcRequestEnvelope{
		Type:           "request",
		RequestID:      uuid.NewString(),
		SourceClientID: s.clientID,
		TargetClientID: ownerClientID,
		Version:        1,
		Method:         "thread-follower-start-turn",
		Params: TurnStartParams{
			ConversationID: threadID,
			TurnStart: TurnStart{
				Request: TurnRequest{
					ThreadID: threadID,
					Input: []TurnInput{
						{
							Type:         "text",
							Text:         prompt,
							TextElements: []string{},
						},
					},
				},
				Context: map[string]any{},
			},
		},
		TimeoutMs: 10000,
	})
}

func (s *Session) SendContinuation(ctx context.Context, threadID, ownerClientID string) error {
	return s.SendTurnStart(ctx, threadID, ownerClientID, DefaultContinuationPrompt)
}
