package instance

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

type apiClient struct {
	t      *testing.T
	server *httptest.Server
	env    *testEnv
}

func newAPIClient(t *testing.T) *apiClient {
	t.Helper()
	env := newTestEnv(t)
	mux := http.NewServeMux()
	NewHandler(env.service, nil).Register(mux)
	handler := httpx.Chain(mux, httpx.CORS([]string{"*"}))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &apiClient{t: t, server: server, env: env}
}

func (c *apiClient) do(method, path string, body any) (*http.Response, []byte) {
	c.t.Helper()
	var reader io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(value)
	case []byte:
		reader = bytes.NewReader(value)
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			c.t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, c.server.URL+path, reader)
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("read response: %v", err)
	}
	return resp, payload
}

func decodeMap(t *testing.T, payload []byte) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatalf("decode response %q: %v", payload, err)
	}
	return result
}

func assertNoSecrets(t *testing.T, payload []byte, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if secret != "" && strings.Contains(string(payload), secret) {
			t.Fatalf("response leaked secret %q: %s", secret, payload)
		}
	}
}

func TestInstanceAPILifecycle(t *testing.T) {
	client := newAPIClient(t)

	// Empty list.
	resp, payload := client.do(http.MethodGet, "/api/instances", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d, body=%s", resp.StatusCode, payload)
	}
	list := decodeMap(t, payload)
	if list["total"].(float64) != 0 {
		t.Fatalf("expected empty list, got %s", payload)
	}
	if instances, ok := list["instances"].([]any); !ok || len(instances) != 0 {
		t.Fatalf("expected empty instances array, got %s", payload)
	}

	// Create.
	createBody := map[string]any{
		"name":        "atelier-demo",
		"api_url":     "http://100.79.24.69:8080",
		"owner_pat":   testPAT,
		"db_host":     "127.0.0.1",
		"db_port":     5432,
		"db_name":     "multica",
		"db_user":     "multica",
		"db_password": testDBPassword,
		"db_sslmode":  "disable",
		"version":     "v0.16.0",
	}
	resp, payload = client.do(http.MethodPost, "/api/instances", createBody)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword)
	created := decodeMap(t, payload)
	instanceID := created["id"].(string)
	if instanceID == "" || created["name"] != "atelier-demo" || created["api_url"] != "http://100.79.24.69:8080" {
		t.Fatalf("unexpected create response: %s", payload)
	}
	if created["has_owner_pat"] != true || created["has_db_password"] != true {
		t.Fatalf("expected secret flags true: %s", payload)
	}
	if created["version"] != "v0.16.0" {
		t.Fatalf("unexpected version: %s", payload)
	}
	if _, exists := created["owner_pat"]; exists {
		t.Fatalf("create response contains owner_pat key: %s", payload)
	}
	if _, exists := created["db_password"]; exists {
		t.Fatalf("create response contains db_password key: %s", payload)
	}
	if location := resp.Header.Get("Location"); location != "/api/instances/"+instanceID {
		t.Fatalf("Location = %q", location)
	}

	// List and get must not leak secrets.
	resp, payload = client.do(http.MethodGet, "/api/instances", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword)
	list = decodeMap(t, payload)
	if list["total"].(float64) != 1 {
		t.Fatalf("list total = %v, want 1", list["total"])
	}

	resp, payload = client.do(http.MethodGet, "/api/instances/"+instanceID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword)
	got := decodeMap(t, payload)
	if got["id"] != instanceID || got["db_port"].(float64) != 5432 {
		t.Fatalf("unexpected get response: %s", payload)
	}

	// PATCH metadata only — secrets preserved.
	resp, payload = client.do(http.MethodPatch, "/api/instances/"+instanceID, map[string]any{
		"name":    "atelier-prod",
		"version": "v0.16.1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword)
	updated := decodeMap(t, payload)
	if updated["name"] != "atelier-prod" || updated["version"] != "v0.16.1" {
		t.Fatalf("patch not applied: %s", payload)
	}
	if updated["has_owner_pat"] != true || updated["has_db_password"] != true {
		t.Fatalf("secret flags lost after patch: %s", payload)
	}
	creds, err := client.env.service.Credentials(t.Context(), instanceID)
	if err != nil {
		t.Fatalf("Credentials: %v", err)
	}
	if creds.OwnerPAT != testPAT || creds.DBPassword != testDBPassword {
		t.Fatalf("secrets changed after metadata patch: %+v", creds)
	}

	// PUT rotating secrets; empty fields preserve, non-empty rotate.
	rotatedPAT := "mca_pat_rotated_http"
	rotatedPassword := "rotated-http-password"
	resp, payload = client.do(http.MethodPut, "/api/instances/"+instanceID, map[string]any{
		"owner_pat":   rotatedPAT,
		"db_password": rotatedPassword,
		"owner_note":  "ignored?",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400, body=%s", resp.StatusCode, payload)
	}
	resp, payload = client.do(http.MethodPut, "/api/instances/"+instanceID, map[string]any{
		"owner_pat":   rotatedPAT,
		"db_password": rotatedPassword,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword, rotatedPAT, rotatedPassword)
	creds, err = client.env.service.Credentials(t.Context(), instanceID)
	if err != nil {
		t.Fatalf("Credentials after put: %v", err)
	}
	if creds.OwnerPAT != rotatedPAT || creds.DBPassword != rotatedPassword {
		t.Fatalf("secrets not rotated over HTTP: %+v", creds)
	}

	// Empty secret on PATCH preserves.
	resp, payload = client.do(http.MethodPatch, "/api/instances/"+instanceID, map[string]any{
		"owner_pat":   "",
		"db_password": "",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty-secret patch status = %d, body=%s", resp.StatusCode, payload)
	}
	creds, err = client.env.service.Credentials(t.Context(), instanceID)
	if err != nil {
		t.Fatalf("Credentials after empty patch: %v", err)
	}
	if creds.OwnerPAT != rotatedPAT || creds.DBPassword != rotatedPassword {
		t.Fatalf("empty patch changed secrets: %+v", creds)
	}

	// Delete then 404.
	resp, payload = client.do(http.MethodDelete, "/api/instances/"+instanceID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d, body=%s", resp.StatusCode, payload)
	}
	if len(payload) != 0 {
		t.Fatalf("delete returned body: %q", payload)
	}
	resp, payload = client.do(http.MethodGet, "/api/instances/"+instanceID, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get deleted status = %d, body=%s", resp.StatusCode, payload)
	}
	errBody := decodeMap(t, payload)
	errorObj := errBody["error"].(map[string]any)
	if errorObj["code"] != "instance_not_found" {
		t.Fatalf("unexpected error code: %s", payload)
	}
}

func TestInstanceAPIValidationAndConflicts(t *testing.T) {
	client := newAPIClient(t)

	// Invalid JSON.
	resp, payload := client.do(http.MethodPost, "/api/instances", "{not json")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, body=%s", resp.StatusCode, payload)
	}
	if decodeMap(t, payload)["error"].(map[string]any)["code"] != "invalid_json" {
		t.Fatalf("unexpected invalid json response: %s", payload)
	}

	// Empty body.
	resp, payload = client.do(http.MethodPost, "/api/instances", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty body status = %d, body=%s", resp.StatusCode, payload)
	}

	// Validation error (422) with fields; secrets echoed in request must not come back.
	resp, payload = client.do(http.MethodPost, "/api/instances", map[string]any{
		"name":      "bad",
		"api_url":   "ftp://example.com",
		"owner_pat": testPAT,
	})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("validation status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword)
	errorObj := decodeMap(t, payload)["error"].(map[string]any)
	if errorObj["code"] != "validation_failed" {
		t.Fatalf("unexpected validation code: %s", payload)
	}
	fields := errorObj["fields"].(map[string]any)
	for _, field := range []string{"api_url", "db_host", "db_name", "db_user"} {
		if _, ok := fields[field]; !ok {
			t.Errorf("expected field error %s, got %s", field, payload)
		}
	}

	// Successful create, then duplicate name -> 409.
	input := validCreateInput()
	createBody := map[string]any{
		"name":        input.Name,
		"api_url":     input.APIURL,
		"owner_pat":   input.OwnerPAT,
		"db_host":     input.DBHost,
		"db_port":     input.DBPort,
		"db_name":     input.DBName,
		"db_user":     input.DBUser,
		"db_password": input.DBPassword,
		"db_sslmode":  input.DBSSLMode,
		"version":     input.Version,
	}
	resp, payload = client.do(http.MethodPost, "/api/instances", createBody)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d, body=%s", resp.StatusCode, payload)
	}
	createdID := decodeMap(t, payload)["id"].(string)
	resp, payload = client.do(http.MethodPost, "/api/instances", createBody)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate status = %d, body=%s", resp.StatusCode, payload)
	}
	assertNoSecrets(t, payload, testPAT, testDBPassword)
	if decodeMap(t, payload)["error"].(map[string]any)["code"] != "instance_name_conflict" {
		t.Fatalf("unexpected conflict response: %s", payload)
	}

	// Missing ID -> 404 for GET/PUT/PATCH/DELETE.
	missing := "/api/instances/does-not-exist"
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		var body any
		if method == http.MethodPut || method == http.MethodPatch {
			body = map[string]any{}
		}
		resp, payload = client.do(method, missing, body)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s missing status = %d, body=%s", method, resp.StatusCode, payload)
		}
	}

	// Unknown method on collection -> 405.
	resp, payload = client.do(http.MethodDelete, "/api/instances", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("collection delete status = %d, body=%s", resp.StatusCode, payload)
	}

	// Oversized body -> 413.
	huge := `{"name":"` + strings.Repeat("x", httpx.MaxBodyBytes+1024) + `"}`
	resp, payload = client.do(http.MethodPost, "/api/instances", huge)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d, body=%s", resp.StatusCode, payload)
	}

	// Trailing JSON -> 400.
	resp, payload = client.do(http.MethodPatch, "/api/instances/"+createdID, `{"name":"a"}{"name":"b"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("trailing json status = %d, body=%s", resp.StatusCode, payload)
	}
}

func TestInstanceAPICORS(t *testing.T) {
	client := newAPIClient(t)
	req, err := http.NewRequest(http.MethodOptions, client.server.URL+"/api/instances", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Origin", "http://localhost:5173")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("options request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("options status = %d", resp.StatusCode)
	}
	if origin := resp.Header.Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want *", origin)
	}
	if methods := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(methods, "PATCH") {
		t.Fatalf("Access-Control-Allow-Methods = %q", methods)
	}
}
