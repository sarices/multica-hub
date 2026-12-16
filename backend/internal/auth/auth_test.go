package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadOrCreateTokenGeneratesAndPersists(t *testing.T) {
	dir := t.TempDir()

	token, generated, err := LoadOrCreateToken("", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateToken() error = %v", err)
	}
	if !generated {
		t.Fatal("generated = false, want true on first call")
	}
	if len(token) != 64 {
		t.Fatalf("token length = %d, want 64 hex chars for 32 bytes", len(token))
	}
	for _, r := range token {
		if !strings.ContainsRune("0123456789abcdef", r) {
			t.Fatalf("token %q is not lowercase hex", token)
		}
	}

	path := filepath.Join(dir, "auth-token")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat auth token file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("auth token file mode = %o, want 600", got)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read auth token file: %v", err)
	}
	if strings.TrimSpace(string(content)) != token {
		t.Fatalf("file content = %q, want token %q", string(content), token)
	}

	reloaded, generatedAgain, err := LoadOrCreateToken("", dir)
	if err != nil {
		t.Fatalf("second LoadOrCreateToken() error = %v", err)
	}
	if generatedAgain {
		t.Fatal("generatedAgain = true, want false when reusing persisted token")
	}
	if reloaded != token {
		t.Fatalf("reloaded token = %q, want %q", reloaded, token)
	}
}

func TestLoadOrCreateTokenUsesConfiguredToken(t *testing.T) {
	dir := t.TempDir()

	token, generated, err := LoadOrCreateToken("  configured-token  ", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateToken() error = %v", err)
	}
	if generated {
		t.Fatal("generated = true, want false for configured token")
	}
	if token != "configured-token" {
		t.Fatalf("token = %q, want configured-token", token)
	}
	if _, err := os.Stat(filepath.Join(dir, "auth-token")); !os.IsNotExist(err) {
		t.Fatalf("auth token file should not be created for configured token, stat err = %v", err)
	}
}

func TestLoadOrCreateTokenRejectsEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "auth-token"), []byte("\n"), 0o600); err != nil {
		t.Fatalf("write empty token file: %v", err)
	}
	if _, _, err := LoadOrCreateToken("", dir); err == nil {
		t.Fatal("LoadOrCreateToken() accepted an empty token file")
	}
}
