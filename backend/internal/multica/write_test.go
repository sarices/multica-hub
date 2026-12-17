package multica

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWriteRequestsAndDecoding(t *testing.T) {
	var requests []*http.Request
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.Clone(context.Background()))
		switch {
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/members/m/1"):
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Status:     "204 No Content",
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case r.Method == http.MethodDelete:
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Status:     "204 No Content",
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case r.Method == http.MethodPatch:
			return jsonHTTPResponse(r, http.StatusOK, `{"id":"m/1","workspace_id":"ws/1","user_id":"u-1","role":"admin","name":"Alice","email":"alice@example.com","avatar_url":null,"created_at":"2026-12-16T03:19:36Z"}`), nil
		case r.Method == http.MethodPost:
			return jsonHTTPResponse(r, http.StatusOK, `{"id":"run-1","autopilot_id":"ap/1","trigger_id":null,"source":"manual","status":"queued","issue_id":null,"task_id":null,"failure_reason":null,"reason_code":null,"triggered_at":"2026-12-16T03:19:36Z","completed_at":null,"created_at":"2026-12-16T03:19:36Z"}`), nil
		}
		return jsonHTTPResponse(r, http.StatusNotFound, `{"error":"not found"}`), nil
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

	if err := client.DeleteWorkspace(ctx, "ws/1"); err != nil {
		t.Fatalf("DeleteWorkspace: %v", err)
	}
	member, err := client.UpdateMemberRole(ctx, "ws/1", "m/1", "admin")
	if err != nil {
		t.Fatalf("UpdateMemberRole: %v", err)
	}
	if member.ID != "m/1" || member.Role != "admin" || member.UserID != "u-1" {
		t.Fatalf("member = %+v", member)
	}
	if err := client.DeleteMember(ctx, "ws/1", "m/1"); err != nil {
		t.Fatalf("DeleteMember: %v", err)
	}
	run, err := client.TriggerAutopilot(ctx, "ws/1", "ap/1", "key-123")
	if err != nil {
		t.Fatalf("TriggerAutopilot: %v", err)
	}
	if run.ID != "run-1" || run.AutopilotID != "ap/1" || run.Status != "queued" {
		t.Fatalf("run = %+v", run)
	}

	if len(requests) != 4 {
		t.Fatalf("requests = %d, want 4", len(requests))
	}
	type wantReq struct {
		method         string
		escapedPath    string
		hasBody        bool
		idempotencyKey string
	}
	wants := []wantReq{
		{http.MethodDelete, "/prefix/api/workspaces/ws%2F1", false, ""},
		{http.MethodPatch, "/prefix/api/workspaces/ws%2F1/members/m%2F1", true, ""},
		{http.MethodDelete, "/prefix/api/workspaces/ws%2F1/members/m%2F1", false, ""},
		{http.MethodPost, "/prefix/api/autopilots/ap%2F1/trigger", false, "key-123"},
	}
	for i, want := range wants {
		req := requests[i]
		if req.Method != want.method {
			t.Errorf("request %d method = %s, want %s", i, req.Method, want.method)
		}
		if got := req.URL.EscapedPath(); got != want.escapedPath {
			t.Errorf("request %d path = %q, want %q", i, got, want.escapedPath)
		}
		if req.URL.RawQuery != "" {
			t.Errorf("request %d query = %q, want empty", i, req.URL.RawQuery)
		}
		if got := req.Header.Get("Authorization"); got != "Bearer mul_secret_pat" {
			t.Errorf("request %d Authorization = %q", i, got)
		}
		if got := req.Header.Get("Accept"); got != "application/json" {
			t.Errorf("request %d Accept = %q", i, got)
		}
		if req.Header.Get("User-Agent") == "" {
			t.Errorf("request %d User-Agent is empty", i)
		}
		if got := req.Header.Get("X-Workspace-ID"); got != "ws/1" {
			t.Errorf("request %d X-Workspace-ID = %q, want ws/1", i, got)
		}
		contentType := req.Header.Get("Content-Type")
		if want.hasBody && contentType != "application/json" {
			t.Errorf("request %d Content-Type = %q, want application/json", i, contentType)
		}
		if !want.hasBody && contentType != "" {
			t.Errorf("request %d Content-Type = %q, want empty", i, contentType)
		}
		if got := req.Header.Get("Idempotency-Key"); got != want.idempotencyKey {
			t.Errorf("request %d Idempotency-Key = %q, want %q", i, got, want.idempotencyKey)
		}
		if strings.Contains(req.URL.String(), "mul_secret_pat") {
			t.Errorf("request %d leaked token into URL", i)
		}
	}
}

func TestWriteMethodsDoNotRetry(t *testing.T) {
	calls := []struct {
		name string
		call func(*Client) error
	}{
		{"delete workspace", func(c *Client) error { return c.DeleteWorkspace(context.Background(), "ws-1") }},
		{"update member role", func(c *Client) error {
			_, err := c.UpdateMemberRole(context.Background(), "ws-1", "m-1", "admin")
			return err
		}},
		{"delete member", func(c *Client) error { return c.DeleteMember(context.Background(), "ws-1", "m-1") }},
		{"trigger autopilot", func(c *Client) error {
			_, err := c.TriggerAutopilot(context.Background(), "ws-1", "ap-1", "key")
			return err
		}},
	}

	for _, tc := range calls {
		for _, mode := range []string{"500", "429", "timeout"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				var count atomic.Int32
				transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
					count.Add(1)
					switch mode {
					case "500":
						return jsonHTTPResponse(r, http.StatusInternalServerError, `{"error":"boom"}`), nil
					case "429":
						resp := jsonHTTPResponse(r, http.StatusTooManyRequests, `{"reason_code":"quota_exceeded","used":1,"reserved":0,"limit":1,"reset_at":"2026-12-18T00:00:00Z"}`)
						resp.Header.Set("Retry-After", "30")
						return resp, nil
					default:
						return nil, context.DeadlineExceeded
					}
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
				err = tc.call(client)
				if err == nil {
					t.Fatal("expected error")
				}
				if count.Load() != 1 {
					t.Fatalf("upstream calls = %d, want 1 (writes must never retry)", count.Load())
				}
				var httpErr *HTTPError
				var transportErr *TransportError
				if mode == "timeout" {
					if !errors.As(err, &transportErr) {
						t.Fatalf("error %T is not *TransportError", err)
					}
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("error = %v, want DeadlineExceeded", err)
					}
				} else if !errors.As(err, &httpErr) {
					t.Fatalf("error %T is not *HTTPError", err)
				}
			})
		}
	}
}

func TestWriteHTTPErrorVariants(t *testing.T) {
	tests := []struct {
		name          string
		status        int
		contentType   string
		body          string
		retryAfter    string
		wantCode      string
		wantReason    string
		wantMsgSub    string
		wantRouteNF   bool
		wantSentinel  error
		wantRetryTime time.Duration
		trigger       bool
	}{
		{
			name:         "json error only",
			status:       http.StatusForbidden,
			contentType:  "application/json",
			body:         `{"error":"insufficient permissions"}`,
			wantMsgSub:   "insufficient permissions",
			wantSentinel: ErrForbidden,
		},
		{
			name:        "json error with code",
			status:      http.StatusConflict,
			contentType: "application/json",
			body:        `{"error":"cancel this workspace's subscription before deleting the workspace","code":"workspace_subscription_active"}`,
			wantCode:    "workspace_subscription_active",
			wantMsgSub:  "cancel this workspace's subscription",
		},
		{
			name:        "qoder conflict without code",
			status:      http.StatusConflict,
			contentType: "application/json",
			body:        `{"error":"Qoder cleanup is pending; retry workspace deletion shortly"}`,
			wantMsgSub:  "Qoder cleanup is pending",
		},
		{
			name:          "429 top level quota",
			status:        http.StatusTooManyRequests,
			contentType:   "application/json",
			body:          `{"reason_code":"quota_exceeded","used":4,"reserved":1,"limit":5,"reset_at":"2026-12-18T00:00:00Z"}`,
			retryAfter:    "30",
			wantCode:      "quota_exceeded",
			wantReason:    "quota_exceeded",
			wantMsgSub:    "autopilot quota exceeded",
			wantSentinel:  ErrRateLimited,
			wantRetryTime: 30 * time.Second,
			trigger:       true,
		},
		{
			name:         "plain text 404 route missing",
			status:       http.StatusNotFound,
			contentType:  "text/plain; charset=utf-8",
			body:         "404 page not found\n",
			wantMsgSub:   "404 page not found",
			wantRouteNF:  true,
			wantSentinel: ErrNotFound,
		},
		{
			name:         "json 404 resource missing",
			status:       http.StatusNotFound,
			contentType:  "application/json",
			body:         `{"error":"workspace not found"}`,
			wantMsgSub:   "workspace not found",
			wantSentinel: ErrNotFound,
		},
		{
			name:        "503 subscription check",
			status:      http.StatusServiceUnavailable,
			contentType: "application/json",
			body:        `{"error":"could not check this workspace's subscription, please try again"}`,
			wantMsgSub:  "could not check this workspace's subscription",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				if tt.retryAfter != "" {
					w.Header().Set("Retry-After", tt.retryAfter)
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			})
			client, _ := newTestClient(t, handler)
			var err error
			if tt.trigger {
				_, err = client.TriggerAutopilot(context.Background(), "ws-1", "ap-1", "key")
			} else {
				err = client.DeleteWorkspace(context.Background(), "ws-1")
			}
			if err == nil {
				t.Fatal("expected error")
			}
			if tt.wantSentinel != nil && !errors.Is(err, tt.wantSentinel) {
				t.Fatalf("errors.Is(%v, %v) = false", err, tt.wantSentinel)
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("error %T is not *HTTPError", err)
			}
			if httpErr.StatusCode != tt.status {
				t.Fatalf("status = %d, want %d", httpErr.StatusCode, tt.status)
			}
			if httpErr.Code != tt.wantCode {
				t.Fatalf("code = %q, want %q", httpErr.Code, tt.wantCode)
			}
			if httpErr.ReasonCode != tt.wantReason {
				t.Fatalf("reason code = %q, want %q", httpErr.ReasonCode, tt.wantReason)
			}
			if httpErr.RouteNotFound != tt.wantRouteNF {
				t.Fatalf("RouteNotFound = %v, want %v", httpErr.RouteNotFound, tt.wantRouteNF)
			}
			if !strings.Contains(httpErr.Message, tt.wantMsgSub) {
				t.Fatalf("message = %q, want substring %q", httpErr.Message, tt.wantMsgSub)
			}
			if strings.Contains(httpErr.Message, `"reason_code"`) {
				t.Fatalf("quota response leaked raw JSON into message: %q", httpErr.Message)
			}
			if httpErr.RetryAfter != tt.wantRetryTime {
				t.Fatalf("retry after = %v, want %v", httpErr.RetryAfter, tt.wantRetryTime)
			}
			if tt.wantReason == "quota_exceeded" {
				if httpErr.Quota == nil || httpErr.Quota.Used != 4 || httpErr.Quota.Reserved != 1 || httpErr.Quota.Limit != 5 || httpErr.Quota.ResetAt != "2026-12-18T00:00:00Z" {
					t.Fatalf("quota = %+v", httpErr.Quota)
				}
			}
		})
	}
}

func TestWriteDecodeErrorAndEmptyBody(t *testing.T) {
	t.Run("invalid json on 200", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{not json`)
		})
		client, _ := newTestClient(t, handler)
		_, err := client.UpdateMemberRole(context.Background(), "ws-1", "m-1", "admin")
		var decodeErr *DecodeError
		if !errors.As(err, &decodeErr) || decodeErr.StatusCode != http.StatusOK {
			t.Fatalf("error = %v, want *DecodeError 200", err)
		}
	})
	t.Run("empty body on 200 with output", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		client, _ := newTestClient(t, handler)
		_, err := client.TriggerAutopilot(context.Background(), "ws-1", "ap-1", "key")
		var decodeErr *DecodeError
		if !errors.As(err, &decodeErr) || decodeErr.StatusCode != http.StatusOK {
			t.Fatalf("error = %v, want *DecodeError 200", err)
		}
	})
	t.Run("invalid timestamp in member", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"m-1","created_at":"not-a-time"}`)
		})
		client, _ := newTestClient(t, handler)
		_, err := client.UpdateMemberRole(context.Background(), "ws-1", "m-1", "admin")
		var decodeErr *DecodeError
		if !errors.As(err, &decodeErr) {
			t.Fatalf("error = %v, want *DecodeError", err)
		}
	})
}

func TestWriteValidationRejectsBeforeRequest(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	client, _ := newTestClient(t, handler)
	ctx := context.Background()
	if err := client.DeleteWorkspace(ctx, "  "); err == nil {
		t.Fatal("empty workspace id should fail")
	}
	if _, err := client.UpdateMemberRole(ctx, "ws-1", "", "admin"); err == nil {
		t.Fatal("empty member id should fail")
	}
	if err := client.DeleteMember(ctx, "ws-1", "  "); err == nil {
		t.Fatal("empty member id should fail")
	}
	if _, err := client.TriggerAutopilot(ctx, "ws-1", "", "key"); err == nil {
		t.Fatal("empty autopilot id should fail")
	}
	if _, err := client.TriggerAutopilot(ctx, "ws-1", "ap-1", strings.Repeat("k", 256)); err == nil {
		t.Fatal("oversized idempotency key should fail")
	}
	if calls.Load() != 0 {
		t.Fatalf("upstream calls = %d, want 0", calls.Load())
	}
}
