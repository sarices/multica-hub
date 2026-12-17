package multica

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ChatSession is the subset of a Multica chat session returned by
// POST /api/chat/sessions that the Hub needs.
type ChatSession struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	AgentID     string `json:"agent_id,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status,omitempty"`
}

// ChatMessageResult is the response returned when a message is posted into a
// chat session. Posting a message enqueues an agent task in Multica.
type ChatMessageResult struct {
	MessageID string `json:"message_id"`
	TaskID    string `json:"task_id,omitempty"`
	Queued    bool   `json:"queued,omitempty"`
	Steered   bool   `json:"steered,omitempty"`
}

// CreateChatSession creates a chat session between the authenticated user
// (the owner PAT) and an agent in workspaceID. It issues one POST request and
// never retries.
func (c *Client) CreateChatSession(ctx context.Context, workspaceID, agentID, title string) (*ChatSession, error) {
	workspace, err := requireWorkspaceID("create chat session", workspaceID)
	if err != nil {
		return nil, err
	}
	agent, err := requireTargetID("agent id", agentID)
	if err != nil {
		return nil, err
	}
	payload := struct {
		AgentID string `json:"agent_id"`
		Title   string `json:"title,omitempty"`
	}{AgentID: agent, Title: strings.TrimSpace(title)}
	var session ChatSession
	if err := c.doWrite(ctx, http.MethodPost, "/api/chat/sessions", workspace, nil, payload, &session); err != nil {
		return nil, err
	}
	if strings.TrimSpace(session.ID) == "" {
		return nil, &DecodeError{
			Method:     http.MethodPost,
			Path:       "/api/chat/sessions",
			StatusCode: http.StatusCreated,
			Err:        fmt.Errorf("missing chat session id"),
		}
	}
	return &session, nil
}

// SendChatMessage posts a message into an existing chat session. The message
// is visible in Multica's chat/side-chat list and enqueues an agent run. It
// issues one POST request and never retries.
func (c *Client) SendChatMessage(ctx context.Context, workspaceID, sessionID, content string) (*ChatMessageResult, error) {
	workspace, err := requireWorkspaceID("send chat message", workspaceID)
	if err != nil {
		return nil, err
	}
	session, err := requireTargetID("chat session id", sessionID)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(content)
	if text == "" {
		return nil, fmt.Errorf("multica: chat message content is required")
	}
	payload := struct {
		Content string `json:"content"`
	}{Content: content}
	var result ChatMessageResult
	path := "/api/chat/sessions/" + url.PathEscape(session) + "/messages"
	if err := c.doWrite(ctx, http.MethodPost, path, workspace, nil, payload, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
