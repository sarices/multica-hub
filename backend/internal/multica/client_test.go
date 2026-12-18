package multica

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/netguard"
)

const testToken = "test-owner-pat"

func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{
		BaseURL:           server.URL,
		Token:             testToken,
		RetryDelay:        -1,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client, server
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonHTTPResponse(r *http.Request, status int, body string) *http.Response {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}
}

func TestNewClientValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{"empty base url", Config{BaseURL: "", Token: "pat"}},
		{"bad scheme", Config{BaseURL: "ftp://example.com", Token: "pat"}},
		{"missing host", Config{BaseURL: "http://", Token: "pat"}},
		{"query in base url", Config{BaseURL: "http://example.com?x=1", Token: "pat"}},
		{"fragment in base url", Config{BaseURL: "http://example.com#frag", Token: "pat"}},
		{"empty token", Config{BaseURL: "http://example.com", Token: "   "}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewClient(tt.cfg); err == nil {
				t.Fatalf("expected error")
			}
		})
	}

	client, err := NewClient(Config{BaseURL: "https://example.com/hub/", Token: " pat "})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if got, want := client.resolve("/api/workspaces", nil), "https://example.com/hub/api/workspaces"; got != want {
		t.Fatalf("resolve = %q, want %q", got, want)
	}
	if client.token != "pat" {
		t.Fatalf("token was not trimmed")
	}
}

func TestDefaultClientBlocksPrivateDestinations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[]`)
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(Config{
		BaseURL:    server.URL,
		Token:      testToken,
		MaxRetries: -1,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = client.ListWorkspaces(context.Background())
	if !errors.Is(err, netguard.ErrBlockedAddress) {
		t.Fatalf("ListWorkspaces error = %v, want netguard.ErrBlockedAddress", err)
	}
}

func TestRequestHeadersAndURL(t *testing.T) {
	var requests []*http.Request
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.Clone(context.Background()))
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/issues"):
			return jsonHTTPResponse(r, http.StatusOK, `{"issues":[],"total":0}`), nil
		case strings.HasSuffix(r.URL.Path, "/runs"):
			return jsonHTTPResponse(r, http.StatusOK, `{"runs":[],"total":0}`), nil
		}
		return jsonHTTPResponse(r, http.StatusOK, `[]`), nil
	})
	client, err := NewClient(Config{
		BaseURL:    "https://instance.example/prefix/",
		Token:      "mul_secret_token",
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	if _, err := client.ListWorkspaces(context.Background()); err != nil {
		t.Fatalf("ListWorkspaces: %v", err)
	}
	if _, err := client.ListIssues(context.Background(), "ws-1", IssueListOptions{
		Statuses: []string{"in_progress", "blocked"},
		Limit:    500,
		Offset:   10,
	}); err != nil {
		t.Fatalf("ListIssues: %v", err)
	}
	if _, err := client.ListAutopilotRuns(context.Background(), "ws-1", "ap/1", AutopilotRunListOptions{
		Limit: 500,
	}); err != nil {
		t.Fatalf("ListAutopilotRuns: %v", err)
	}

	if len(requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(requests))
	}
	for _, r := range requests {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer mul_secret_token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("User-Agent is empty")
		}
		if strings.Contains(r.URL.String(), "mul_secret_token") {
			t.Errorf("token leaked into URL %q", r.URL.String())
		}
	}

	if got, want := requests[0].URL.String(), "https://instance.example/prefix/api/workspaces"; got != want {
		t.Errorf("workspaces URL = %q, want %q", got, want)
	}
	if got := requests[0].Header.Get("X-Workspace-ID"); got != "" {
		t.Errorf("workspaces X-Workspace-ID = %q, want empty", got)
	}

	issueReq := requests[1]
	if got, want := issueReq.URL.Path, "/prefix/api/issues"; got != want {
		t.Errorf("issues path = %q, want %q", got, want)
	}
	if got := issueReq.URL.Query().Get("statuses"); got != "in_progress,blocked" {
		t.Errorf("statuses = %q", got)
	}
	if got := issueReq.URL.Query().Get("status"); got != "" {
		t.Errorf("status = %q, want empty", got)
	}
	if got := issueReq.URL.Query().Get("limit"); got != "100" {
		t.Errorf("limit = %q, want clamped 100", got)
	}
	if got := issueReq.URL.Query().Get("offset"); got != "10" {
		t.Errorf("offset = %q", got)
	}
	if got := issueReq.Header.Get("X-Workspace-ID"); got != "ws-1" {
		t.Errorf("issues X-Workspace-ID = %q", got)
	}

	runReq := requests[2]
	if got, want := runReq.URL.EscapedPath(), "/prefix/api/autopilots/ap%2F1/runs"; got != want {
		t.Errorf("runs path = %q, want %q", got, want)
	}
	if got := runReq.URL.Query().Get("limit"); got != "100" {
		t.Errorf("runs limit = %q, want clamped 100", got)
	}
	if got := runReq.Header.Get("X-Workspace-ID"); got != "ws-1" {
		t.Errorf("runs X-Workspace-ID = %q", got)
	}
}

func TestListIssuesSingleStatusQuery(t *testing.T) {
	var lastQuery string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"issues":[],"total":0}`)
	})
	client, _ := newTestClient(t, handler)
	if _, err := client.ListIssues(context.Background(), "ws-1", IssueListOptions{Statuses: []string{"blocked"}}); err != nil {
		t.Fatalf("ListIssues: %v", err)
	}
	if !strings.Contains(lastQuery, "status=blocked") || strings.Contains(lastQuery, "statuses=") {
		t.Fatalf("query = %q, want single status param", lastQuery)
	}
}

func TestHTTPErrorEnvelopeAndSentinels(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		sentinel   error
		wantCode   string
		wantMsgSub string
	}{
		{
			name:       "forbidden with code",
			status:     http.StatusForbidden,
			body:       `{"error":"insufficient permissions","code":"forbidden_role"}`,
			sentinel:   ErrForbidden,
			wantCode:   "forbidden_role",
			wantMsgSub: "insufficient permissions",
		},
		{
			name:       "unauthorized",
			status:     http.StatusUnauthorized,
			body:       `{"error":"invalid token"}`,
			sentinel:   ErrUnauthorized,
			wantMsgSub: "invalid token",
		},
		{
			name:       "not found",
			status:     http.StatusNotFound,
			body:       `{"error":"workspace not found"}`,
			sentinel:   ErrNotFound,
			wantMsgSub: "workspace not found",
		},
		{
			name:       "bad request plain text",
			status:     http.StatusBadRequest,
			body:       strings.Repeat("bad request ", 200),
			wantMsgSub: "bad request",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			})
			client, _ := newTestClient(t, handler)
			_, err := client.ListWorkspaces(context.Background())
			if err == nil {
				t.Fatal("expected error")
			}
			if calls.Load() != 1 {
				t.Fatalf("calls = %d, want 1 (client errors must not retry)", calls.Load())
			}
			if tt.sentinel != nil && !errors.Is(err, tt.sentinel) {
				t.Fatalf("errors.Is(%v, %v) = false", err, tt.sentinel)
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("error %T is not *HTTPError", err)
			}
			if httpErr.StatusCode != tt.status || httpErr.Method != http.MethodGet || httpErr.Path != "/api/workspaces" {
				t.Fatalf("unexpected HTTPError: %+v", httpErr)
			}
			if tt.wantCode != "" && httpErr.Code != tt.wantCode {
				t.Fatalf("code = %q, want %q", httpErr.Code, tt.wantCode)
			}
			if !strings.Contains(httpErr.Message, tt.wantMsgSub) {
				t.Fatalf("message = %q, want substring %q", httpErr.Message, tt.wantMsgSub)
			}
			if len(httpErr.Message) > 600 {
				t.Fatalf("message not truncated: %d bytes", len(httpErr.Message))
			}
			if strings.Contains(err.Error(), testToken) {
				t.Fatalf("token leaked into error: %v", err)
			}
		})
	}
}

func TestRetryThenSuccess(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"error":"temporarily unavailable"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[]`)
	})
	client, _ := newTestClient(t, handler)
	workspaces, err := client.ListWorkspaces(context.Background())
	if err != nil {
		t.Fatalf("ListWorkspaces: %v", err)
	}
	if len(workspaces) != 0 {
		t.Fatalf("workspaces = %d, want 0", len(workspaces))
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestRetryExhaustedReportsHTTPError(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, `{"error":"upstream boom"}`)
	})
	client, _ := newTestClient(t, handler)
	_, err := client.ListWorkspaces(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 (initial + 1 retry)", calls.Load())
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("error = %v, want *HTTPError 502", err)
	}
	if !strings.Contains(httpErr.Message, "upstream boom") {
		t.Fatalf("message = %q", httpErr.Message)
	}
}

func TestMaxRetriesNegativeDisablesRetry(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{BaseURL: server.URL, Token: testToken, MaxRetries: -1, RetryDelay: -1, AllowPrivateHosts: true})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := client.ListWorkspaces(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestRetryAfter429(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"slow down"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[]`)
	})
	client, _ := newTestClient(t, handler)
	if _, err := client.ListWorkspaces(context.Background()); err != nil {
		t.Fatalf("ListWorkspaces: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestDecodeErrorNotRetried(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html>not json</html>`)
	})
	client, _ := newTestClient(t, handler)
	_, err := client.ListWorkspaces(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	if !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("error = %v", err)
	}
}

func TestTransportErrorRetriedOnce(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("connection reset")
		}
		return jsonHTTPResponse(r, http.StatusOK, `[]`), nil
	})
	client, err := NewClient(Config{
		BaseURL:    "http://instance.invalid",
		Token:      testToken,
		HTTPClient: &http.Client{Transport: transport},
		RetryDelay: -1,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := client.ListWorkspaces(context.Background()); err != nil {
		t.Fatalf("ListWorkspaces: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestTransportErrorExhaustsRetry(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("connection refused")
	})
	client, err := NewClient(Config{
		BaseURL:    "http://instance.invalid",
		Token:      testToken,
		HTTPClient: &http.Client{Transport: transport},
		RetryDelay: -1,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := client.ListWorkspaces(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestContextCancellation(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[]`)
	})
	client, _ := newTestClient(t, handler)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.ListWorkspaces(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("calls = %d, want 0", calls.Load())
	}

	// Cancellation during the retry wait returns promptly without a second call.
	firstDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `{"error":"down"}`)
		close(firstDone)
	}))
	t.Cleanup(server.Close)
	slowClient, err := NewClient(Config{
		BaseURL:           server.URL,
		Token:             testToken,
		RetryDelay:        time.Hour,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := slowClient.ListWorkspaces(ctx2)
		errc <- err
	}()
	<-firstDone
	cancel2()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("retry wait did not observe context cancellation")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestParseRetryAfter(t *testing.T) {
	if got := parseRetryAfter("2"); got != 2*time.Second {
		t.Fatalf("2s = %v", got)
	}
	if got := parseRetryAfter("0"); got != 0 {
		t.Fatalf("0 = %v", got)
	}
	if got := parseRetryAfter("-5"); got != 0 {
		t.Fatalf("-5 = %v", got)
	}
	if got := parseRetryAfter("nonsense"); got != 0 {
		t.Fatalf("nonsense = %v", got)
	}
	future := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	if got := parseRetryAfter(future); got <= 0 || got > 5*time.Second {
		t.Fatalf("future date = %v", got)
	}
	past := time.Now().Add(-3 * time.Second).UTC().Format(http.TimeFormat)
	if got := parseRetryAfter(past); got != 0 {
		t.Fatalf("past date = %v", got)
	}
}

func TestParseTimePtr(t *testing.T) {
	if got, err := parseTimePtr(nil, "field"); err != nil || !got.IsZero() {
		t.Fatalf("nil = %v, %v", got, err)
	}
	empty := "  "
	if got, err := parseTimePtr(&empty, "field"); err != nil || !got.IsZero() {
		t.Fatalf("empty = %v, %v", got, err)
	}
	raw := "2026-12-16T11:00:00.123456+08:00"
	got, err := parseTimePtr(&raw, "field")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := time.Date(2026, 12, 16, 3, 0, 0, 123456000, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	date := "2026-12-16"
	if got, err := parseTimePtr(&date, "field"); err != nil || got.Format("2006-01-02") != date {
		t.Fatalf("date = %v, %v", got, err)
	}
	bad := "not-a-time"
	if _, err := parseTimePtr(&bad, "field"); err == nil {
		t.Fatal("expected error for invalid timestamp")
	}
}

func TestWorkspaceIDRequired(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonHTTPResponse(r, http.StatusOK, `[]`), nil
	})
	client, err := NewClient(Config{
		BaseURL:    "http://instance.invalid",
		Token:      testToken,
		HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx := context.Background()
	if _, err := client.ListMembers(ctx, "  "); err == nil {
		t.Error("ListMembers accepted empty workspace id")
	}
	if _, err := client.ListIssues(ctx, "", IssueListOptions{}); err == nil {
		t.Error("ListIssues accepted empty workspace id")
	}
	if _, err := client.ListIssuesByStatus(ctx, ""); err == nil {
		t.Error("ListIssuesByStatus accepted empty workspace id")
	}
	if _, err := client.ListAutopilots(ctx, ""); err == nil {
		t.Error("ListAutopilots accepted empty workspace id")
	}
	if _, err := client.ListAutopilotRuns(ctx, "", "ap-1", AutopilotRunListOptions{}); err == nil {
		t.Error("ListAutopilotRuns accepted empty workspace id")
	}
	if _, err := client.ListAutopilotRuns(ctx, "ws-1", "", AutopilotRunListOptions{}); err == nil {
		t.Error("ListAutopilotRuns accepted empty autopilot id")
	}
	if _, err := client.ListRuntimes(ctx, ""); err == nil {
		t.Error("ListRuntimes accepted empty workspace id")
	}
	if _, err := client.ListAgents(ctx, ""); err == nil {
		t.Error("ListAgents accepted empty workspace id")
	}
	if calls.Load() != 0 {
		t.Fatalf("calls = %d, want 0", calls.Load())
	}
}

func TestListAgentsFiltersArchived(t *testing.T) {
	var rawQuery string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[
			{"id":"a1","workspace_id":"ws-1","name":"Active","status":"active","runtime_id":"rt-1","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","archived_at":null},
			{"id":"a2","workspace_id":"ws-1","name":"Archived","status":"archived","runtime_id":"rt-1","created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-02T00:00:00Z","archived_at":"2026-11-02T00:00:00Z"}
		]`)
	})
	client, _ := newTestClient(t, handler)
	agents, err := client.ListAgents(context.Background(), "ws-1")
	if err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	if len(agents) != 1 || agents[0].ID != "a1" {
		t.Fatalf("agents = %+v, want only a1", agents)
	}
	if rawQuery != "" {
		t.Fatalf("query = %q, want no include_archived on public ListAgents", rawQuery)
	}
}

func TestListMembersGuestCapabilityAndListSquads(t *testing.T) {
	var memberCapability, squadWorkspace, squadCapability string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/workspaces/ws-1/members":
			memberCapability = r.Header.Get("X-Client-Capabilities")
			writeJSONString(w, `[
				{"id":"m-guest","workspace_id":"ws-1","user_id":"u-guest","role":"guest","project_ids":["p-1"],"created_at":"2026-12-01T00:00:00Z","name":"Guest User","email":"guest@example.com","avatar_url":null}
			]`)
		case "/api/squads":
			squadWorkspace = r.Header.Get("X-Workspace-ID")
			squadCapability = r.Header.Get("X-Client-Capabilities")
			writeJSONString(w, `[
				{"id":"s-1","workspace_id":"ws-1","name":"Ops","leader_id":"a-1","handoff_mode":"mention","member_count":3,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-02T00:00:00Z","archived_at":null}
			]`)
		default:
			writeJSONStatus(w, http.StatusNotFound, `{"error":"not found"}`)
		}
	})
	client, _ := newTestClient(t, handler)
	ctx := context.Background()

	members, err := client.ListMembers(ctx, "ws-1")
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if memberCapability != workspaceGuestsCapability {
		t.Fatalf("members X-Client-Capabilities = %q, want %q", memberCapability, workspaceGuestsCapability)
	}
	if len(members) != 1 || members[0].Role != "guest" || members[0].Name != "Guest User" {
		t.Fatalf("members = %+v", members)
	}

	squads, err := client.ListSquads(ctx, "ws-1")
	if err != nil {
		t.Fatalf("ListSquads: %v", err)
	}
	if squadWorkspace != "ws-1" {
		t.Fatalf("squads X-Workspace-ID = %q", squadWorkspace)
	}
	if squadCapability != "" {
		t.Fatalf("squads X-Client-Capabilities = %q, want empty", squadCapability)
	}
	if len(squads) != 1 || squads[0].ID != "s-1" || squads[0].Name != "Ops" ||
		squads[0].LeaderID != "a-1" || squads[0].MemberCount != 3 ||
		!squads[0].CreatedAt.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("squads = %+v", squads)
	}
}

func TestHTTPErrorEnvelopeMessageCodeFormatting(t *testing.T) {
	header := http.Header{}
	header.Set("Retry-After", "1")
	body := []byte(`{"error":"nope","code":"denied"}`)
	err := newHTTPError(http.StatusForbidden, http.MethodGet, "/api/workspaces", header, body)
	if err.RetryAfter != time.Second {
		t.Fatalf("RetryAfter = %v", err.RetryAfter)
	}
	if !strings.Contains(err.Error(), "HTTP 403 (denied): nope") {
		t.Fatalf("Error() = %q", err.Error())
	}
}

func TestReadResponseBodyLimit(t *testing.T) {
	big := strings.Repeat("x", maxResponseBytes+1)
	if _, err := readResponseBody(strings.NewReader(big)); err == nil {
		t.Fatal("expected size limit error")
	}
}
