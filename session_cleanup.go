package acpagent

import (
	"context"
	"errors"
	"fmt"

	acp "github.com/coder/acp-go-sdk"
)

const unknownSessionCode = -32002

type newSessionObserverKey struct{}

// WithNewSessionObserver calls observe when a session/new response supplies an
// ID, before applying session configuration. The observer must return promptly.
func WithNewSessionObserver(ctx context.Context, observe func(acp.SessionId)) context.Context {
	return context.WithValue(ctx, newSessionObserverKey{}, observe)
}

var errSessionDeleteUnsupported = errors.New("required session/delete is unsupported by the ACP provider")

// CheckSessionDeletion verifies that the initialized provider supports session/delete.
func (a *Agent) CheckSessionDeletion(ctx context.Context) error {
	client, err := a.sessionClient(ctx)
	if err != nil {
		return err
	}
	if client.sessionCapabilities().Delete == nil {
		return errSessionDeleteUnsupported
	}
	return nil
}

// CleanupSession releases an active ACP session when the provider supports
// session/close. If deleteHistory is true, it also requires session/delete.
func (a *Agent) CleanupSession(ctx context.Context, id acp.SessionId, deleteHistory bool) error {
	if id == "" {
		return errSessionIDRequired
	}
	client, err := a.sessionClient(ctx)
	if err != nil {
		return err
	}
	return client.cleanupSession(ctx, id, deleteHistory)
}

func (a *Agent) sessionClient(ctx context.Context) (*Client, error) {
	select {
	case a.initializationGate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	client := a.client
	closed := a.closed
	<-a.initializationGate

	if closed || client == nil {
		return nil, errors.New("acp client is unavailable for session cleanup")
	}
	return client, nil
}

func (c *Client) sessionCapabilities() acp.SessionCapabilities {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.agentCaps.SessionCapabilities
}

func (c *Client) cleanupSession(ctx context.Context, id acp.SessionId, deleteHistory bool) error {
	caps := c.sessionCapabilities()

	var closeErr error
	if caps.Close != nil {
		_, closeErr = c.conn.CloseSession(ctx, acp.CloseSessionRequest{SessionId: id})
		var remote *acp.RequestError
		if errors.As(closeErr, &remote) && remote.Code == unknownSessionCode {
			closeErr = nil
		}
		if closeErr != nil {
			closeErr = fmt.Errorf("session/close: %w", closeErr)
		}
	}
	if !deleteHistory {
		return closeErr
	}
	if caps.Delete == nil {
		return errors.Join(closeErr, errSessionDeleteUnsupported)
	}
	_, err := c.conn.UnstableDeleteSession(ctx, acp.UnstableDeleteSessionRequest{SessionId: id})
	if err != nil {
		err = fmt.Errorf("required session/delete: %w", err)
	}
	return errors.Join(closeErr, err)
}
