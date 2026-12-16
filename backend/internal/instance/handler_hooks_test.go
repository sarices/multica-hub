package instance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sarices/multica-hub/backend/internal/httpx"
)

func TestChangeHookFiresOnCreateUpdateDeleteNotGet(t *testing.T) {
	env := newTestEnv(t)
	handler := NewHandler(env.service, nil)
	var changes atomic.Int32
	handler.SetOnChange(func() { changes.Add(1) })
	mux := http.NewServeMux()
	handler.Register(mux)
	server := httptest.NewServer(httpx.Chain(mux, httpx.CORS([]string{"*"})))
	t.Cleanup(server.Close)
	client := &apiClient{t: t, server: server, env: env}

	resp, payload := client.do(http.MethodPost, "/api/instances", map[string]any{
		"name": "atelier-demo", "api_url": "http://100.79.24.69:8080", "owner_pat": testPAT,
		"db_host": "127.0.0.1", "db_name": "multica", "db_user": "multica", "db_password": testDBPassword,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", resp.StatusCode, payload)
	}
	id := decodeMap(t, payload)["id"].(string)
	waitForCount(t, &changes, 1)

	resp, payload = client.do(http.MethodGet, "/api/instances/"+id, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get = %d %s", resp.StatusCode, payload)
	}
	if got := changes.Load(); got != 1 {
		t.Fatalf("GET must not trigger refresh hook, count = %d", got)
	}

	resp, payload = client.do(http.MethodPatch, "/api/instances/"+id, map[string]any{"name": "renamed"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch = %d %s", resp.StatusCode, payload)
	}
	waitForCount(t, &changes, 2)

	resp, _ = client.do(http.MethodDelete, "/api/instances/"+id, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	waitForCount(t, &changes, 3)
}

func TestCreateAndUpdateVersionValidators(t *testing.T) {
	env := newTestEnv(t)
	handler := NewHandler(env.service, nil)
	handler.SetCreateValidator(func(ctx context.Context, in CreateInput) (string, error) {
		if in.DBName == "unsupported" {
			return "", &VersionError{Code: "unsupported_version", Message: "unsupported Multica version v0.15.0"}
		}
		return "v0.16.0", nil
	})
	handler.SetUpdateValidator(func(ctx context.Context, id string, in UpdateInput) (string, error) {
		if in.DBHost != nil && *in.DBHost == "bad-host" {
			return "", &VersionError{Code: "unsupported_version", Message: "bad db"}
		}
		if in.DBHost != nil {
			return "v0.16.1", nil
		}
		return "", nil
	})
	mux := http.NewServeMux()
	handler.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := &apiClient{t: t, server: server, env: env}

	resp, payload := client.do(http.MethodPost, "/api/instances", map[string]any{
		"name": "bad", "api_url": "http://100.79.24.69:8080", "owner_pat": testPAT,
		"db_host": "127.0.0.1", "db_name": "unsupported", "db_user": "multica",
	})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(payload), "unsupported_version") {
		t.Fatalf("unsupported create = %d %s", resp.StatusCode, payload)
	}

	resp, payload = client.do(http.MethodPost, "/api/instances", map[string]any{
		"name": "good", "api_url": "http://100.79.24.69:8080", "owner_pat": testPAT,
		"db_host": "127.0.0.1", "db_name": "multica", "db_user": "multica",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", resp.StatusCode, payload)
	}
	created := decodeMap(t, payload)
	if created["version"] != "v0.16.0" {
		t.Fatalf("create did not persist detected version: %s", payload)
	}
	id := created["id"].(string)

	resp, payload = client.do(http.MethodPatch, "/api/instances/"+id, map[string]any{"db_host": "bad-host"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(payload), "unsupported_version") {
		t.Fatalf("bad update = %d %s", resp.StatusCode, payload)
	}
	resp, payload = client.do(http.MethodPatch, "/api/instances/"+id, map[string]any{"db_host": "good-host"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("good update = %d %s", resp.StatusCode, payload)
	}
	if decodeMap(t, payload)["version"] != "v0.16.1" {
		t.Fatalf("update did not store detected version: %s", payload)
	}
}

func waitForCount(t *testing.T, counter *atomic.Int32, want int32) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if counter.Load() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("hook count = %d, want %d", counter.Load(), want)
}
