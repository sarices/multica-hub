package instance

import (
	"net/http"
	"net/http/httptest"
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
