package httpapi

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testHandler(t *testing.T, staticDir string) http.Handler {
	t.Helper()

	server, err := New(Options{
		Version:   "test",
		StaticDir: staticDir,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return server.Handler()
}

func writeTestFrontend(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	files := map[string]string{
		"index.html":           "<!doctype html><title>Multica Hub</title>",
		"assets/app-abc123.js": "console.log('hub')",
		"favicon.png":          "png",
	}
	for name, content := range files {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("MkdirAll(%q) error = %v", target, err)
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", target, err)
		}
	}
	return dir
}

func TestHealth(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := response.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := response.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := response.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Fatalf("Referrer-Policy = %q", got)
	}
	if got := response.Header().Get("Content-Security-Policy"); got == "" {
		t.Fatal("Content-Security-Policy is empty")
	}
	if got := response.Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("Strict-Transport-Security on HTTP = %q, want empty", got)
	}

	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != "ok" || body["service"] != "multica-hub" || len(body) != 2 {
		t.Fatalf("body = %+v", body)
	}
	if _, ok := body["version"]; ok {
		t.Fatalf("health response leaked version: %+v", body)
	}
}

func TestHealthSecurityHeadersOverHTTPS(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	request.TLS = &tls.ConnectionState{}
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if got := response.Header().Get("Strict-Transport-Security"); got != "max-age=31536000; includeSubDomains" {
		t.Fatalf("Strict-Transport-Security = %q", got)
	}
}

func TestVersionEndpoint(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var body versionResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Version != "test" {
		t.Fatalf("version = %q, want test", body.Version)
	}
}

func TestVersionEndpointRejectsWrites(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodPost, "/api/version", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}

func TestHealthSupportsHead(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodHead, "/api/health", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if response.Body.Len() != 0 {
		t.Fatalf("HEAD response body = %q, want empty", response.Body.String())
	}
}

func TestHealthRejectsUnsupportedMethod(t *testing.T) {
	handler := testHandler(t, "")
	request := httptest.NewRequest(http.MethodPost, "/api/health", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
	if got := response.Header().Get("Allow"); got != "GET, HEAD" {
		t.Fatalf("Allow = %q, want GET, HEAD", got)
	}
}

func TestUnknownAPIReturnsJSON(t *testing.T) {
	handler := testHandler(t, writeTestFrontend(t))

	for _, requestPath := range []string{"/api", "/api/instances"} {
		request := httptest.NewRequest(http.MethodGet, requestPath, nil)
		response := httptest.NewRecorder()

		handler.ServeHTTP(response, request)

		if response.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want %d", requestPath, response.Code, http.StatusNotFound)
		}
		if !strings.Contains(response.Body.String(), `"code":"not_found"`) {
			t.Fatalf("%s: body = %q", requestPath, response.Body.String())
		}
	}
}

func TestStaticFilesAndSPAFallback(t *testing.T) {
	handler := testHandler(t, writeTestFrontend(t))

	tests := []struct {
		name            string
		path            string
		wantStatus      int
		wantBody        string
		wantCache       string
		wantContentType string
	}{
		{
			name:            "root serves index",
			path:            "/",
			wantStatus:      http.StatusOK,
			wantBody:        "<title>Multica Hub</title>",
			wantCache:       "no-cache",
			wantContentType: "text/html; charset=utf-8",
		},
		{
			name:            "client route falls back to index",
			path:            "/instances/demo/overview",
			wantStatus:      http.StatusOK,
			wantBody:        "<title>Multica Hub</title>",
			wantCache:       "no-cache",
			wantContentType: "text/html; charset=utf-8",
		},
		{
			name:            "hashed asset is served directly",
			path:            "/assets/app-abc123.js",
			wantStatus:      http.StatusOK,
			wantBody:        "console.log('hub')",
			wantCache:       "public, max-age=31536000, immutable",
			wantContentType: "text/javascript; charset=utf-8",
		},
		{
			name:            "root file is served",
			path:            "/favicon.png",
			wantStatus:      http.StatusOK,
			wantBody:        "png",
			wantCache:       "public, max-age=3600",
			wantContentType: "image/png",
		},
		{
			name:       "missing asset is not replaced with index",
			path:       "/assets/missing.js",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "missing root file is not replaced with index",
			path:       "/missing.txt",
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tt.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %q", response.Code, tt.wantStatus, response.Body.String())
			}
			if tt.wantBody != "" && !strings.Contains(response.Body.String(), tt.wantBody) {
				t.Fatalf("body = %q, want it to contain %q", response.Body.String(), tt.wantBody)
			}
			if tt.wantCache != "" && response.Header().Get("Cache-Control") != tt.wantCache {
				t.Fatalf("Cache-Control = %q, want %q", response.Header().Get("Cache-Control"), tt.wantCache)
			}
			if tt.wantContentType != "" && response.Header().Get("Content-Type") != tt.wantContentType {
				t.Fatalf("Content-Type = %q, want %q", response.Header().Get("Content-Type"), tt.wantContentType)
			}
		})
	}
}

func TestStaticHandlerRejectsWrites(t *testing.T) {
	handler := testHandler(t, writeTestFrontend(t))
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}

func TestNewRejectsMissingStaticIndex(t *testing.T) {
	if _, err := New(Options{StaticDir: t.TempDir()}); err == nil {
		t.Fatal("New() error = nil, want an error")
	}
}

func TestRegisteredRoutesTakePrecedenceOverFallback(t *testing.T) {
	handler, err := New(Options{
		Version:   "test",
		StaticDir: writeTestFrontend(t),
		Register: func(mux *http.ServeMux) {
			mux.HandleFunc("GET /api/registered", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, r, http.StatusOK, map[string]string{"status": "registered"})
			})
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	server := handler.Handler()

	request := httptest.NewRequest(http.MethodGet, "/api/registered", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"registered"`) {
		t.Fatalf("registered route = %d %q", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/not-registered", nil)
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"code":"not_found"`) {
		t.Fatalf("unknown API route = %d %q", response.Code, response.Body.String())
	}
}

func TestStaticHandlerDoesNotEscapeRoot(t *testing.T) {
	parent := t.TempDir()
	staticDir := filepath.Join(parent, "dist")
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("index"), 0o644); err != nil {
		t.Fatalf("WriteFile(index.html) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(parent, "secret.txt"), []byte("TOP_SECRET"), 0o644); err != nil {
		t.Fatalf("WriteFile(secret.txt) error = %v", err)
	}

	handler := testHandler(t, staticDir)
	for _, requestPath := range []string{"/../secret.txt", "/%2e%2e/secret.txt"} {
		request := httptest.NewRequest(http.MethodGet, requestPath, nil)
		response := httptest.NewRecorder()

		handler.ServeHTTP(response, request)
		if response.Code == http.StatusTemporaryRedirect || response.Code == http.StatusMovedPermanently {
			redirect := httptest.NewRequest(http.MethodGet, response.Header().Get("Location"), nil)
			response = httptest.NewRecorder()
			handler.ServeHTTP(response, redirect)
		}

		if response.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want %d", requestPath, response.Code, http.StatusNotFound)
		}
		if strings.Contains(response.Body.String(), "TOP_SECRET") {
			t.Fatalf("%s: response leaked a file outside the static root", requestPath)
		}
	}
}
