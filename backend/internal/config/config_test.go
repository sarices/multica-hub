package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HUB_ADDR", "")
	t.Setenv("HUB_DATA_DIR", "")
	t.Setenv("HUB_DB_PATH", "")
	t.Setenv("HUB_ENCRYPTION_KEY", "")
	t.Setenv("HUB_ENCRYPTION_KEY_FILE", "")
	t.Setenv("HUB_STATIC_DIR", "")
	t.Setenv("HUB_POLL_INTERVAL", "")
	t.Setenv("HUB_CORS_ORIGINS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != "0.0.0.0:8080" {
		t.Fatalf("Addr = %q, want %q", cfg.Addr, "0.0.0.0:8080")
	}
	if cfg.StaticDir != "" {
		t.Fatalf("StaticDir = %q, want empty", cfg.StaticDir)
	}
	if cfg.DataDir != "./data" || cfg.DBPath != "data/multica-hub.db" {
		t.Fatalf("unexpected data paths: %+v", cfg)
	}
	if cfg.EncryptionKeyFile != "data/master.key" {
		t.Fatalf("EncryptionKeyFile = %q", cfg.EncryptionKeyFile)
	}
	if cfg.PollInterval != time.Minute {
		t.Fatalf("PollInterval = %s", cfg.PollInterval)
	}
	if len(cfg.CORSOrigins) != 1 || cfg.CORSOrigins[0] != "*" {
		t.Fatalf("CORSOrigins = %v", cfg.CORSOrigins)
	}
}

func TestLoadCustomValues(t *testing.T) {
	t.Setenv("HUB_ADDR", "0.0.0.0:9090")
	t.Setenv("HUB_STATIC_DIR", "  ../web/dist  ")
	t.Setenv("HUB_DATA_DIR", "/var/lib/hub")
	t.Setenv("HUB_DB_PATH", "/var/lib/hub/custom.db")
	t.Setenv("HUB_ENCRYPTION_KEY", "deadbeef")
	t.Setenv("HUB_ENCRYPTION_KEY_FILE", "/run/secrets/hub.key")
	t.Setenv("HUB_POLL_INTERVAL", "30s")
	t.Setenv("HUB_CORS_ORIGINS", "http://100.79.24.69:3100, https://hub.example.test")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != "0.0.0.0:9090" {
		t.Fatalf("Addr = %q, want %q", cfg.Addr, "0.0.0.0:9090")
	}
	if cfg.StaticDir != "../web/dist" {
		t.Fatalf("StaticDir = %q, want %q", cfg.StaticDir, "../web/dist")
	}
	if cfg.DataDir != "/var/lib/hub" || cfg.DBPath != "/var/lib/hub/custom.db" {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if cfg.EncryptionKey != "deadbeef" || cfg.EncryptionKeyFile != "/run/secrets/hub.key" {
		t.Fatalf("unexpected key cfg: %+v", cfg)
	}
	if cfg.PollInterval != 30*time.Second {
		t.Fatalf("PollInterval = %s", cfg.PollInterval)
	}
	if len(cfg.CORSOrigins) != 2 || cfg.CORSOrigins[0] != "http://100.79.24.69:3100" || cfg.CORSOrigins[1] != "https://hub.example.test" {
		t.Fatalf("CORSOrigins = %v", cfg.CORSOrigins)
	}
}

func TestLoadRejectsInvalidAddr(t *testing.T) {
	t.Setenv("HUB_ADDR", "not-an-address")
	t.Setenv("HUB_STATIC_DIR", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
}

func TestLoadRejectsInvalidPollInterval(t *testing.T) {
	t.Setenv("HUB_ADDR", "")
	for _, raw := range []string{"soon", "0s", "-5s"} {
		t.Setenv("HUB_POLL_INTERVAL", raw)
		if _, err := Load(); err == nil {
			t.Fatalf("expected error for HUB_POLL_INTERVAL=%q", raw)
		}
	}
}
