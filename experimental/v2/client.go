package v2

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/coder/acp-go-sdk"
)

var (
	ErrNotInitialized           = errors.New("ACP v2 connection is not initialized")
	ErrInitializationInProgress = errors.New("ACP v2 initialization is in progress")
	ErrAlreadyInitialized       = errors.New("ACP v2 connection is already initialized")
)

// ClientSideConnection makes typed ACP v2 Preview calls over stdio.
type ClientSideConnection struct {
	conn     *acp.Connection
	handlers ClientHandlers

	mu           sync.Mutex
	initializing bool
	initialized  bool
}

// NewClientSideConnection binds handlers to the agent's stdin and stdout.
// The caller owns the streams and agent process.
func NewClientSideConnection(handlers ClientHandlers, peerInput io.Writer, peerOutput io.Reader, opts ...acp.ConnectionOption) *ClientSideConnection {
	c := &ClientSideConnection{handlers: handlers}
	options := append([]acp.ConnectionOption{acp.WithStrictResponses()}, opts...)
	c.conn = acp.NewConnection(c.handleInbound, peerInput, peerOutput, options...)
	return c
}

// Done closes on receive shutdown or writer invalidation; it does not join the reader.
func (c *ClientSideConnection) Done() <-chan struct{} { return c.conn.Done() }

// NotificationsDone closes after the transport stops reading and all queued
// notification handlers have returned.
// After writer invalidation, close or unblock the borrowed reader before waiting.
func (c *ClientSideConnection) NotificationsDone() <-chan struct{} {
	return c.conn.NotificationsDone()
}

// Initialize requests ACP version 2. A zero ProtocolVersion defaults to 2.
// One successful initialization enables subsequent authentication and session
// calls. A caller can retry a failed initialization. Concurrent initialization
// calls and calls after success return errors.
func (c *ClientSideConnection) Initialize(ctx context.Context, req InitializeRequest) (response InitializeResponse, err error) {
	if req.ProtocolVersion != 0 && req.ProtocolVersion != ProtocolVersionNumber {
		return response, acp.NewInvalidParams("the Preview client requires protocolVersion 2")
	}
	req.ProtocolVersion = ProtocolVersionNumber
	if err := c.checkTransport(ctx); err != nil {
		return response, err
	}
	c.mu.Lock()
	switch {
	case c.initialized:
		c.mu.Unlock()
		return response, ErrAlreadyInitialized
	case c.initializing:
		c.mu.Unlock()
		return response, ErrInitializationInProgress
	default:
		c.initializing = true
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.initializing = false
		c.initialized = err == nil
		c.mu.Unlock()
	}()

	raw, err := acp.SendRequest[json.RawMessage](c.conn, ctx, AgentMethodInitialize, req)
	if err != nil {
		return response, classifyInitializeError(err)
	}
	return decodeInitializeResponse(raw)
}

func (c *ClientSideConnection) checkTransport(ctx context.Context) error {
	select {
	case <-c.Done():
		return acp.ErrPeerDisconnected
	default:
		return ctx.Err()
	}
}

func (c *ClientSideConnection) ready(ctx context.Context) error {
	c.mu.Lock()
	initialized := c.initialized
	c.mu.Unlock()
	if !initialized {
		return ErrNotInitialized
	}
	return c.checkTransport(ctx)
}

func call[T any](c *ClientSideConnection, ctx context.Context, method string, req any) (T, error) {
	if err := c.ready(ctx); err != nil {
		var zero T
		return zero, err
	}
	return acp.SendRequest[T](c.conn, ctx, method, req)
}

func (c *ClientSideConnection) LoginAuth(ctx context.Context, req LoginAuthRequest) (LoginAuthResponse, error) {
	return call[LoginAuthResponse](c, ctx, AgentMethodAuthLogin, req)
}

func (c *ClientSideConnection) LogoutAuth(ctx context.Context, req LogoutAuthRequest) (LogoutAuthResponse, error) {
	return call[LogoutAuthResponse](c, ctx, AgentMethodAuthLogout, req)
}

func (c *ClientSideConnection) NewSession(ctx context.Context, req NewSessionRequest) (NewSessionResponse, error) {
	if err := c.ready(ctx); err != nil {
		return NewSessionResponse{}, err
	}
	if err := validateInitialConfigOptions(req.ConfigOptions); err != nil {
		return NewSessionResponse{}, acp.NewInvalidParams(err.Error())
	}
	return call[NewSessionResponse](c, ctx, AgentMethodSessionNew, req)
}

func (c *ClientSideConnection) ResumeSession(ctx context.Context, req ResumeSessionRequest) (ResumeSessionResponse, error) {
	if err := c.ready(ctx); err != nil {
		return ResumeSessionResponse{}, err
	}
	if err := validateInitialConfigOptions(req.ConfigOptions); err != nil {
		return ResumeSessionResponse{}, acp.NewInvalidParams(err.Error())
	}
	return call[ResumeSessionResponse](c, ctx, AgentMethodSessionResume, req)
}

func (c *ClientSideConnection) ListSessions(ctx context.Context, req ListSessionsRequest) (ListSessionsResponse, error) {
	return call[ListSessionsResponse](c, ctx, AgentMethodSessionList, req)
}

func (c *ClientSideConnection) CloseSession(ctx context.Context, req CloseSessionRequest) (CloseSessionResponse, error) {
	return call[CloseSessionResponse](c, ctx, AgentMethodSessionClose, req)
}

// DeleteSession deletes an existing session. Send it only when the agent
// advertises session.delete.
func (c *ClientSideConnection) DeleteSession(ctx context.Context, req DeleteSessionRequest) (DeleteSessionResponse, error) {
	if err := c.ready(ctx); err != nil {
		return DeleteSessionResponse{}, err
	}
	if req.SessionID == "" {
		return DeleteSessionResponse{}, acp.NewInvalidParams("sessionId is required")
	}
	return call[DeleteSessionResponse](c, ctx, AgentMethodSessionDelete, req)
}

// SessionOptions asks which config options a session would start with without
// creating or resuming it. Send it only when the agent advertises session.options.
func (c *ClientSideConnection) SessionOptions(ctx context.Context, req SessionOptionsRequest) (SessionOptionsResponse, error) {
	if err := c.ready(ctx); err != nil {
		return SessionOptionsResponse{}, err
	}
	if req.Cwd == "" {
		return SessionOptionsResponse{}, acp.NewInvalidParams("cwd is required")
	}
	return call[SessionOptionsResponse](c, ctx, AgentMethodSessionOptions, req)
}

// SetSessionTitle sets a session title. Send it only when the agent advertises
// session.title. The response title is the normalized value the agent stored.
func (c *ClientSideConnection) SetSessionTitle(ctx context.Context, req SetSessionTitleRequest) (SetSessionTitleResponse, error) {
	if err := c.ready(ctx); err != nil {
		return SetSessionTitleResponse{}, err
	}
	if req.SessionID == "" || strings.TrimSpace(req.Title) == "" {
		return SetSessionTitleResponse{}, acp.NewInvalidParams("sessionId and title are required")
	}
	return call[SetSessionTitleResponse](c, ctx, AgentMethodSessionSetTitle, req)
}

// AuthStatus queries the agent's authentication status. Send it only when the
// agent advertises auth.status.
func (c *ClientSideConnection) AuthStatus(ctx context.Context, req AuthStatusRequest) (AuthStatusResponse, error) {
	return call[AuthStatusResponse](c, ctx, AgentMethodAuthStatus, req)
}

// CancelToolCall requests cancellation of one tool call. Send it only when the
// tool call currently advertises capabilities.cancel. An acknowledgement only
// accepts the request; the final status arrives as a tool call update.
func (c *ClientSideConnection) CancelToolCall(ctx context.Context, req CancelToolCallRequest) (CancelToolCallResponse, error) {
	if err := c.ready(ctx); err != nil {
		return CancelToolCallResponse{}, err
	}
	if req.SessionID == "" || req.ToolCallID == "" {
		return CancelToolCallResponse{}, acp.NewInvalidParams("sessionId and toolCallId are required")
	}
	return call[CancelToolCallResponse](c, ctx, AgentMethodToolCallCancel, req)
}

func (c *ClientSideConnection) SetSessionConfigOption(ctx context.Context, req SetSessionConfigOptionRequest) (SetSessionConfigOptionResponse, error) {
	return call[SetSessionConfigOptionResponse](c, ctx, AgentMethodSessionSetConfigOption, req)
}

// Prompt returns the message ID at acceptance. Foreground outcomes arrive
// separately through the session update handler.
func (c *ClientSideConnection) Prompt(ctx context.Context, req PromptRequest) (PromptResponse, error) {
	return call[PromptResponse](c, ctx, AgentMethodSessionPrompt, req)
}

// Cancel sends session/cancel as a notification.
func (c *ClientSideConnection) Cancel(ctx context.Context, note CancelSessionNotification) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	return c.conn.SendNotification(ctx, AgentMethodSessionCancel, note)
}

// CancelTerminal requests cancellation of one terminal. An empty response only
// acknowledges the request; the terminal's exit arrives as a terminal update.
func (c *ClientSideConnection) CancelTerminal(ctx context.Context, req CancelTerminalRequest) (CancelTerminalResponse, error) {
	return call[CancelTerminalResponse](c, ctx, AgentMethodTerminalCancel, req)
}
