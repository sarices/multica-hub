// Package multica implements a read-only HTTP client for a self-hosted
// Multica instance's REST API.
//
// The client authenticates with an owner personal access token
// (Authorization: Bearer mul_...) and only ever issues GET requests. It reads
// workspaces, workspace members, issues grouped by status, autopilots and
// their run history, agent runtimes, and agents.
package multica

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/netguard"
)

const (
	// DefaultTimeout bounds a single HTTP request when Config.Timeout and
	// Config.HTTPClient are both unset.
	DefaultTimeout = 15 * time.Second
	// DefaultMaxRetries is the number of retries after the initial attempt.
	DefaultMaxRetries = 1
	// DefaultRetryDelay is the pause between the initial attempt and its retry.
	DefaultRetryDelay = 200 * time.Millisecond
	// MaxRetryAfterDelay caps a server-provided Retry-After hint.
	MaxRetryAfterDelay = 5 * time.Second
	// DefaultIssuePageSize is the page size used when paginating issues.
	DefaultIssuePageSize = 100
	// maxIssuePageSize is the largest page Multica will return for issues.
	maxIssuePageSize = 100
	// DefaultMaxIssuePages guards against a misbehaving instance that never
	// ends an issue listing (100 issues per page by default).
	DefaultMaxIssuePages = 200
	// DefaultMaxAutopilotRunsPerAutopilot bounds how many recent runs of each
	// autopilot are included in a snapshot.
	DefaultMaxAutopilotRunsPerAutopilot = 100
	// DefaultAutopilotRunLookback stops paginating older autopilot runs once
	// the instance returns history older than this window.
	DefaultAutopilotRunLookback = 7 * 24 * time.Hour
	// maxAutopilotRunPageSize is the largest page Multica returns for runs.
	maxAutopilotRunPageSize = 100
	// maxResponseBytes caps a decoded response body at 64 MiB.
	maxResponseBytes = 64 << 20
	// workspaceGuestsCapability tells Multica the caller can render guest
	// members, so member listings include workspace guests.
	workspaceGuestsCapability = "workspace-guests-v1"
)

var (
	// ErrUnauthorized matches HTTP 401 responses via errors.Is.
	ErrUnauthorized = errors.New("multica: unauthorized")
	// ErrForbidden matches HTTP 403 responses via errors.Is.
	ErrForbidden = errors.New("multica: forbidden")
	// ErrNotFound matches HTTP 404 responses via errors.Is.
	ErrNotFound = errors.New("multica: not found")
	// ErrRateLimited matches HTTP 429 responses via errors.Is.
	ErrRateLimited = errors.New("multica: rate limited")
)

// HTTPError describes a non-2xx response from the Multica instance.
type HTTPError struct {
	StatusCode int
	Method     string
	Path       string
	Code       string
	Message    string
	RetryAfter time.Duration
	// ReasonCode is the top-level reason_code returned by some endpoints
	// (notably the autopilot trigger quota rejection), where the body has no
	// standard error envelope.
	ReasonCode string
	// Quota carries the parsed top-level quota rejection payload, when present.
	Quota *QuotaExceeded
	// RouteNotFound is true when the upstream answered 404 with a non-JSON
	// body (chi's plain-text "404 page not found"), which means the route is
	// absent rather than the requested resource.
	RouteNotFound bool
}

// QuotaExceeded is the top-level JSON body returned by POST
// /api/autopilots/{id}/trigger when the autopilot quota is exhausted.
type QuotaExceeded struct {
	ReasonCode string `json:"reason_code"`
	Used       int64  `json:"used"`
	Reserved   int64  `json:"reserved"`
	Limit      int64  `json:"limit"`
	ResetAt    string `json:"reset_at"`
}

// TransportError describes a write request that failed before a complete HTTP
// response was received. The request may or may not have reached the upstream
// server, so callers must treat the outcome as unknown.
type TransportError struct {
	Method     string
	Path       string
	StatusCode int
	Err        error
}

// Error implements error without exposing request headers or credentials.
func (e *TransportError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("multica: %s %s: read response after HTTP %d: %v", e.Method, e.Path, e.StatusCode, e.Err)
	}
	return fmt.Sprintf("multica: %s %s: %v", e.Method, e.Path, e.Err)
}

// Unwrap exposes the underlying error for errors.Is / errors.As.
func (e *TransportError) Unwrap() error { return e.Err }

// DecodeError describes a 2xx write response whose body could not be decoded.
// The upstream accepted the request, but the response shape was unexpected.
type DecodeError struct {
	Method     string
	Path       string
	StatusCode int
	Err        error
}

// Error implements error.
func (e *DecodeError) Error() string {
	return fmt.Sprintf("multica: %s %s: decode response (HTTP %d): %v", e.Method, e.Path, e.StatusCode, e.Err)
}

// Unwrap exposes the underlying error for errors.Is / errors.As.
func (e *DecodeError) Unwrap() error { return e.Err }

// Error implements error. It never includes request headers or the PAT.
func (e *HTTPError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	if e.Code != "" && !strings.Contains(msg, e.Code) {
		return fmt.Sprintf("multica: %s %s: HTTP %d (%s): %s", e.Method, e.Path, e.StatusCode, e.Code, msg)
	}
	return fmt.Sprintf("multica: %s %s: HTTP %d: %s", e.Method, e.Path, e.StatusCode, msg)
}

// Unwrap maps common status codes to sentinel errors for errors.Is.
func (e *HTTPError) Unwrap() error {
	switch e.StatusCode {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusTooManyRequests:
		return ErrRateLimited
	default:
		return nil
	}
}

// Config configures a read-only Multica API client.
type Config struct {
	// BaseURL is the Multica instance origin, for example
	// http://100.79.24.69:8080. A path prefix is preserved.
	BaseURL string
	// Token is the instance owner PAT (mul_...).
	Token string
	// HTTPClient optionally overrides the HTTP client used for requests.
	HTTPClient *http.Client
	// AllowPrivateHosts disables the outbound SSRF address guard. It exists
	// only for tests that talk to loopback httptest servers; production
	// callers must leave it false.
	AllowPrivateHosts bool
	// Timeout bounds a single request when HTTPClient is nil.
	// Zero or negative selects DefaultTimeout.
	Timeout time.Duration
	// MaxRetries is how many times a transient failure is retried.
	// Zero selects DefaultMaxRetries (1); a negative value disables retries.
	MaxRetries int
	// RetryDelay is the pause before a retry when the server gives no
	// Retry-After hint. Zero selects DefaultRetryDelay; a negative value
	// disables waiting (useful in tests).
	RetryDelay time.Duration
	// IssuePageSize is the page size used when listing all issues.
	// Zero selects DefaultIssuePageSize (100); values are clamped to 1..100.
	IssuePageSize int
	// MaxIssuePages bounds issue pagination. Zero selects
	// DefaultMaxIssuePages.
	MaxIssuePages int
	// MaxAutopilotRunsPerAutopilot bounds the run history fetched for each
	// autopilot by FetchSnapshot. Zero selects
	// DefaultMaxAutopilotRunsPerAutopilot (100); a negative value removes the
	// per-autopilot cap.
	MaxAutopilotRunsPerAutopilot int
	// AutopilotRunLookback stops snapshot run pagination once a page reaches
	// history older than this window. Zero selects
	// DefaultAutopilotRunLookback (7 days); a negative value disables the
	// lookback cutoff.
	AutopilotRunLookback time.Duration
}

// Client is a read-only Multica API client. It is safe for concurrent use.
type Client struct {
	baseURL              *url.URL
	token                string
	httpClient           *http.Client
	maxRetries           int
	retryDelay           time.Duration
	retryWaitDisabled    bool
	issuePageSize        int
	maxIssuePages        int
	maxAutopilotRuns     int
	autopilotRunLookback time.Duration
	now                  func() time.Time
}

// NewClient validates cfg and creates a read-only Multica API client.
func NewClient(cfg Config) (*Client, error) {
	rawBase := strings.TrimSpace(cfg.BaseURL)
	if rawBase == "" {
		return nil, errors.New("multica: base URL is required")
	}
	base, err := url.Parse(rawBase)
	if err != nil {
		return nil, fmt.Errorf("multica: invalid base URL: %w", err)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, fmt.Errorf("multica: invalid base URL scheme %q (want http or https)", base.Scheme)
	}
	if base.Host == "" {
		return nil, errors.New("multica: base URL must include a host")
	}
	if base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("multica: base URL must not include a query or fragment")
	}
	base.Path = strings.TrimRight(base.Path, "/")
	base.RawPath = ""

	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, errors.New("multica: owner PAT is required")
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = DefaultTimeout
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		if !cfg.AllowPrivateHosts {
			transport.DialContext = netguard.DialContext(netguard.DefaultLookupIP)
		}
		httpClient = &http.Client{Timeout: timeout, Transport: transport}
	}

	maxRetries := cfg.MaxRetries
	if maxRetries == 0 {
		maxRetries = DefaultMaxRetries
	}
	if maxRetries < 0 {
		maxRetries = 0
	}

	retryDelay := cfg.RetryDelay
	retryWaitDisabled := false
	if retryDelay == 0 {
		retryDelay = DefaultRetryDelay
	}
	if retryDelay < 0 {
		retryDelay = 0
		retryWaitDisabled = true
	}

	pageSize := cfg.IssuePageSize
	if pageSize <= 0 {
		pageSize = DefaultIssuePageSize
	}
	if pageSize > maxIssuePageSize {
		pageSize = maxIssuePageSize
	}

	maxPages := cfg.MaxIssuePages
	if maxPages <= 0 {
		maxPages = DefaultMaxIssuePages
	}

	maxRuns := cfg.MaxAutopilotRunsPerAutopilot
	if maxRuns == 0 {
		maxRuns = DefaultMaxAutopilotRunsPerAutopilot
	}
	if maxRuns < 0 {
		maxRuns = -1
	}

	lookback := cfg.AutopilotRunLookback
	if lookback == 0 {
		lookback = DefaultAutopilotRunLookback
	}
	if lookback < 0 {
		lookback = -1
	}

	return &Client{
		baseURL:              base,
		token:                token,
		httpClient:           httpClient,
		maxRetries:           maxRetries,
		retryDelay:           retryDelay,
		retryWaitDisabled:    retryWaitDisabled,
		issuePageSize:        pageSize,
		maxIssuePages:        maxPages,
		maxAutopilotRuns:     maxRuns,
		autopilotRunLookback: lookback,
		now:                  time.Now,
	}, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, workspaceID string, out any, extraHeaders ...map[string]string) error {
	endpoint := c.resolve(path, query)
	attempts := c.maxRetries + 1
	var lastErr error

	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return fmt.Errorf("multica: build GET %s: %w", path, err)
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "multica-hub")
		if workspaceID != "" {
			req.Header.Set("X-Workspace-ID", workspaceID)
		}
		for _, headers := range extraHeaders {
			for key, value := range headers {
				req.Header.Set(key, value)
			}
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("multica: GET %s: %w", path, err)
			if attempt < attempts-1 {
				if err := ctx.Err(); err != nil {
					return err
				}
				if waitErr := sleepContext(ctx, c.retryDelay); waitErr != nil {
					return waitErr
				}
				continue
			}
			return lastErr
		}

		body, readErr := readResponseBody(resp.Body)
		closeErr := resp.Body.Close()
		if readErr == nil && closeErr != nil {
			readErr = closeErr
		}
		if readErr != nil {
			lastErr = fmt.Errorf("multica: GET %s: read response: %w", path, readErr)
			if attempt < attempts-1 {
				if err := ctx.Err(); err != nil {
					return err
				}
				if waitErr := sleepContext(ctx, c.retryDelay); waitErr != nil {
					return waitErr
				}
				continue
			}
			return lastErr
		}

		if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
			if out == nil || len(bytes.TrimSpace(body)) == 0 {
				return nil
			}
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("multica: GET %s: decode response: %w", path, err)
			}
			return nil
		}

		httpErr := newHTTPError(resp.StatusCode, http.MethodGet, path, resp.Header, body)
		lastErr = httpErr
		if attempt < attempts-1 && isRetryableStatus(resp.StatusCode) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if waitErr := sleepContext(ctx, c.retryWait(httpErr.RetryAfter)); waitErr != nil {
				return waitErr
			}
			continue
		}
		return httpErr
	}

	return lastErr
}

// resolve builds the request URL. path must be an already path-escaped
// absolute path such as "/api/workspaces"; it is appended to the base URL's
// path prefix.
func (c *Client) resolve(path string, query url.Values) string {
	u := *c.baseURL
	u.RawPath = strings.TrimRight(c.baseURL.EscapedPath(), "/") + path
	if unescaped, err := url.PathUnescape(u.RawPath); err == nil {
		u.Path = unescaped
	} else {
		u.Path = u.RawPath
		u.RawPath = ""
	}
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	} else {
		u.RawQuery = ""
	}
	return u.String()
}

func (c *Client) retryWait(retryAfter time.Duration) time.Duration {
	if c.retryWaitDisabled {
		return 0
	}
	wait := c.retryDelay
	if retryAfter > wait {
		wait = retryAfter
	}
	if wait > MaxRetryAfterDelay {
		wait = MaxRetryAfterDelay
	}
	return wait
}

func isRetryableStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func readResponseBody(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxResponseBytes {
		return nil, fmt.Errorf("response exceeds %d bytes", maxResponseBytes)
	}
	return data, nil
}

func newHTTPError(status int, method, path string, header http.Header, body []byte) *HTTPError {
	e := &HTTPError{
		StatusCode: status,
		Method:     method,
		Path:       path,
		RetryAfter: parseRetryAfter(header.Get("Retry-After")),
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed != "" {
		var envelope struct {
			Error   string `json:"error"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &envelope) == nil {
			e.Code = envelope.Code
			switch {
			case envelope.Error != "":
				e.Message = envelope.Error
			case envelope.Message != "":
				e.Message = envelope.Message
			}
		}
		var topLevel struct {
			ReasonCode string `json:"reason_code"`
		}
		if json.Unmarshal(body, &topLevel) == nil && topLevel.ReasonCode != "" {
			e.ReasonCode = topLevel.ReasonCode
			if e.Code == "" {
				e.Code = topLevel.ReasonCode
			}
			var quota QuotaExceeded
			if json.Unmarshal(body, &quota) == nil {
				e.Quota = &quota
			}
			if e.Message == "" {
				if e.ReasonCode == "quota_exceeded" {
					e.Message = "autopilot quota exceeded"
				} else {
					e.Message = "rate limited"
				}
			}
		}
		if e.Message == "" && status == http.StatusNotFound && !looksLikeJSONObject(trimmed) {
			e.RouteNotFound = true
		}
		if e.Message == "" {
			e.Message = truncateMessage(trimmed)
		}
	}
	if e.Message == "" {
		e.Message = http.StatusText(status)
	}
	return e
}

func looksLikeJSONObject(trimmed string) bool {
	return strings.HasPrefix(trimmed, "{") && json.Valid([]byte(trimmed))
}

func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds <= 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		if wait := time.Until(t); wait > 0 {
			return wait
		}
	}
	return 0
}

func truncateMessage(s string) string {
	const limit = 512
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= limit {
		return s
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
