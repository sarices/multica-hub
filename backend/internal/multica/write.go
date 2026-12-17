package multica

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const maxIdempotencyKeyLength = 255

func requireTargetID(what, raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", fmt.Errorf("multica: %s is required", what)
	}
	return id, nil
}

// DeleteWorkspace deletes a workspace and all of its data. It issues a single
// DELETE request and never retries.
func (c *Client) DeleteWorkspace(ctx context.Context, workspaceID string) error {
	id, err := requireWorkspaceID("delete workspace", workspaceID)
	if err != nil {
		return err
	}
	return c.doWrite(ctx, http.MethodDelete, "/api/workspaces/"+url.PathEscape(id), id, nil, nil, nil)
}

// UpdateMemberRole changes a workspace member's role. memberID is the
// workspace member row id (GET /api/workspaces/{id}/members returns it as
// "id"), not the user id. It issues a single PATCH request and never retries.
func (c *Client) UpdateMemberRole(ctx context.Context, workspaceID, memberID, role string) (*Member, error) {
	id, err := requireWorkspaceID("update member role", workspaceID)
	if err != nil {
		return nil, err
	}
	member, err := requireTargetID("member id", memberID)
	if err != nil {
		return nil, err
	}
	payload := struct {
		Role string `json:"role"`
	}{Role: role}
	var raw wireMember
	path := "/api/workspaces/" + url.PathEscape(id) + "/members/" + url.PathEscape(member)
	if err := c.doWrite(ctx, http.MethodPatch, path, id, nil, payload, &raw); err != nil {
		return nil, err
	}
	members, err := convertMembers([]wireMember{raw})
	if err != nil {
		return nil, &DecodeError{Method: http.MethodPatch, Path: path, StatusCode: http.StatusOK, Err: err}
	}
	return &members[0], nil
}

// DeleteMember removes a member from a workspace. memberID is the workspace
// member row id, not the user id. It issues a single DELETE request and never
// retries.
func (c *Client) DeleteMember(ctx context.Context, workspaceID, memberID string) error {
	id, err := requireWorkspaceID("delete member", workspaceID)
	if err != nil {
		return err
	}
	member, err := requireTargetID("member id", memberID)
	if err != nil {
		return err
	}
	path := "/api/workspaces/" + url.PathEscape(id) + "/members/" + url.PathEscape(member)
	return c.doWrite(ctx, http.MethodDelete, path, id, nil, nil, nil)
}

// TriggerAutopilot dispatches a manual run for an autopilot. The workspace is
// sent via X-Workspace-ID. A non-empty idempotencyKey is forwarded in the
// Idempotency-Key header so the upstream instance can deduplicate repeats.
// It issues a single POST request and never retries.
func (c *Client) TriggerAutopilot(ctx context.Context, workspaceID, autopilotID, idempotencyKey string) (*AutopilotRun, error) {
	id, err := requireWorkspaceID("trigger autopilot", workspaceID)
	if err != nil {
		return nil, err
	}
	autopilot, err := requireTargetID("autopilot id", autopilotID)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if len(key) > maxIdempotencyKeyLength {
		return nil, fmt.Errorf("multica: idempotency key must be at most %d characters", maxIdempotencyKeyLength)
	}
	headers := map[string]string{}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	var raw wireAutopilotRun
	path := "/api/autopilots/" + url.PathEscape(autopilot) + "/trigger"
	if err := c.doWrite(ctx, http.MethodPost, path, id, headers, nil, &raw); err != nil {
		return nil, err
	}
	runs, err := convertAutopilotRuns([]wireAutopilotRun{raw})
	if err != nil {
		return nil, &DecodeError{Method: http.MethodPost, Path: path, StatusCode: http.StatusOK, Err: err}
	}
	return &runs[0], nil
}

// doWrite sends one mutating HTTP request without retrying. A mutating request
// may have taken effect upstream before a timeout or connection failure, so
// transport failures are returned as *TransportError and must be treated as an
// unknown outcome by callers.
func (c *Client) doWrite(ctx context.Context, method, path, workspaceID string, headers map[string]string, body, out any) error {
	var bodyReader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("multica: encode %s %s request: %w", method, path, err)
		}
		bodyReader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.resolve(path, nil), bodyReader)
	if err != nil {
		return fmt.Errorf("multica: build %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "multica-hub")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if workspaceID != "" {
		req.Header.Set("X-Workspace-ID", workspaceID)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return &TransportError{Method: method, Path: path, Err: err}
	}

	responseBody, readErr := readResponseBody(resp.Body)
	closeErr := resp.Body.Close()
	if readErr == nil && closeErr != nil {
		readErr = closeErr
	}
	if readErr != nil {
		return &TransportError{Method: method, Path: path, StatusCode: resp.StatusCode, Err: readErr}
	}

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		if out == nil {
			return nil
		}
		if len(bytes.TrimSpace(responseBody)) == 0 {
			return &DecodeError{Method: method, Path: path, StatusCode: resp.StatusCode, Err: fmt.Errorf("empty response body")}
		}
		if err := json.Unmarshal(responseBody, out); err != nil {
			return &DecodeError{Method: method, Path: path, StatusCode: resp.StatusCode, Err: err}
		}
		return nil
	}
	return newHTTPError(resp.StatusCode, method, path, resp.Header, responseBody)
}
