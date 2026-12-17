package multica

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestChatSessionAndMessageRequests(t *testing.T) {
	var requests []*http.Request
	var bodies []string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Clone(context.Background()))
		bodies = append(bodies, string(raw))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/prefix/api/chat/sessions":
			return jsonHTTPResponse(r, http.StatusCreated, `{"id":"sess-1","workspace_id":"ws-1","agent_id":"agent-1","title":"Multica Hub 告警","status":"active"}`), nil
		case r.Method == http.MethodPost && r.URL.Path == "/prefix/api/chat/sessions/sess-1/messages":
			return jsonHTTPResponse(r, http.StatusCreated, `{"message_id":"msg-1","task_id":"task-1","queued":true}`), nil
		case r.Method == http.MethodPost && r.URL.Path == "/prefix/api/chat/sessions/empty-id/messages":
			return jsonHTTPResponse(r, http.StatusCreated, `{"message_id":"msg-1"}`), nil
		case r.Method == http.MethodPost && r.URL.Path == "/prefix/api/chat/sessions/bad/messages":
			return jsonHTTPResponse(r, http.StatusBadRequest, `{"error":"chat session is archived"}`), nil
		default:
			return jsonHTTPResponse(r, http.StatusNotFound, `{"error":"not found"}`), nil
		}
	})
	client, err := NewClient(Config{
		BaseURL:    "https://instance.example/prefix/",
		Token:      "mul_secret_pat",
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()

	session, err := client.CreateChatSession(ctx, "ws-1", "agent-1", "Multica Hub 告警")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	if session.ID != "sess-1" || session.WorkspaceID != "ws-1" || session.AgentID != "agent-1" {
		t.Fatalf("session = %+v", session)
	}
	result, err := client.SendChatMessage(ctx, "ws-1", "sess-1", "告警正文")
	if err != nil {
		t.Fatalf("SendChatMessage: %v", err)
	}
	if result.MessageID != "msg-1" || !result.Queued {
		t.Fatalf("result = %+v", result)
	}
	if _, err := client.SendChatMessage(ctx, "ws-1", "bad", "x"); err == nil {
		t.Fatal("SendChatMessage accepted archived session")
	} else {
		var httpErr *HTTPError
		if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusBadRequest {
			t.Fatalf("err = %v, want HTTP 400", err)
		}
	}
	if _, err := client.SendChatMessage(ctx, "ws-1", "", "x"); err == nil {
		t.Fatal("SendChatMessage accepted empty session id")
	}
	if _, err := client.SendChatMessage(ctx, "ws-1", "sess-1", "   "); err == nil {
		t.Fatal("SendChatMessage accepted empty content")
	}
	if _, err := client.CreateChatSession(ctx, "", "agent-1", "t"); err == nil {
		t.Fatal("CreateChatSession accepted empty workspace id")
	}

	if len(requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(requests))
	}
	if requests[0].Header.Get("Authorization") != "Bearer mul_secret_pat" ||
		requests[0].Header.Get("X-Workspace-ID") != "ws-1" {
		t.Fatalf("create headers = %v", requests[0].Header)
	}
	if requests[1].Header.Get("X-Workspace-ID") != "ws-1" {
		t.Fatalf("send headers = %v", requests[1].Header)
	}
	var createBody struct {
		AgentID string `json:"agent_id"`
		Title   string `json:"title"`
	}
	if err := json.Unmarshal([]byte(bodies[0]), &createBody); err != nil {
		t.Fatalf("decode create body: %v", err)
	}
	if createBody.AgentID != "agent-1" || createBody.Title != "Multica Hub 告警" {
		t.Fatalf("create body = %+v", createBody)
	}
	var sendBody struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(bodies[1]), &sendBody); err != nil {
		t.Fatalf("decode send body: %v", err)
	}
	if sendBody.Content != "告警正文" {
		t.Fatalf("send body = %+v", sendBody)
	}
}

func TestCreateChatSessionRequiresID(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonHTTPResponse(r, http.StatusCreated, `{"title":"no id"}`), nil
	})
	client, err := NewClient(Config{
		BaseURL:    "https://instance.example",
		Token:      "mul_secret_pat",
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = client.CreateChatSession(context.Background(), "ws-1", "agent-1", "t")
	if err == nil || !strings.Contains(err.Error(), "missing chat session id") {
		t.Fatalf("CreateChatSession error = %v, want missing chat session id", err)
	}
}
