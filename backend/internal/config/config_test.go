package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HUB_ADDR", "")
	t.Setenv("HUB_STATIC_DIR", "")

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
}

func TestLoadCustomValues(t *testing.T) {
	t.Setenv("HUB_ADDR", "0.0.0.0:9090")
	t.Setenv("HUB_STATIC_DIR", "  ../web/dist  ")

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
}

func TestLoadRejectsInvalidAddr(t *testing.T) {
	t.Setenv("HUB_ADDR", "not-an-address")
	t.Setenv("HUB_STATIC_DIR", "")

	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
}

func TestLoadBackendDefaults(t *testing.T) {
	for _, key := range []string{
		"HUB_ADDR", "HUB_STATIC_DIR", "HUB_DATA_DIR", "HUB_DB_PATH",
		"HUB_ENCRYPTION_KEY", "HUB_ENCRYPTION_KEY_FILE", "HUB_CORS_ORIGINS",
		"HUB_POLL_INTERVAL", "HUB_REQUEST_TIMEOUT",
	} {
		t.Setenv(key, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DataDir != "./data" || cfg.DBPath != "data/multica-hub.db" || cfg.EncryptionKeyFile != "data/master.key" {
		t.Fatalf("storage defaults = %+v", cfg)
	}
	if cfg.PollInterval != 60*time.Second || cfg.RequestTimeout != 15*time.Second {
		t.Fatalf("timeouts = %v / %v", cfg.PollInterval, cfg.RequestTimeout)
	}
	if len(cfg.CORSOrigins) != 1 || cfg.CORSOrigins[0] != "*" {
		t.Fatalf("CORSOrigins = %v, want [*]", cfg.CORSOrigins)
	}
}

func TestLoadBackendCustomSettings(t *testing.T) {
	t.Setenv("HUB_ADDR", "0.0.0.0:9100")
	t.Setenv("HUB_DATA_DIR", "/var/lib/multica-hub")
	t.Setenv("HUB_DB_PATH", "/var/lib/multica-hub/hub.db")
	t.Setenv("HUB_ENCRYPTION_KEY", "test-encryption-key")
	t.Setenv("HUB_ENCRYPTION_KEY_FILE", "/run/secrets/master.key")
	t.Setenv("HUB_CORS_ORIGINS", "http://localhost:5173, https://hub.example.com")
	t.Setenv("HUB_POLL_INTERVAL", "30s")
	t.Setenv("HUB_REQUEST_TIMEOUT", "5s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != "0.0.0.0:9100" || cfg.DataDir != "/var/lib/multica-hub" ||
		cfg.DBPath != "/var/lib/multica-hub/hub.db" ||
		cfg.EncryptionKey != "test-encryption-key" ||
		cfg.EncryptionKeyFile != "/run/secrets/master.key" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if len(cfg.CORSOrigins) != 2 || cfg.CORSOrigins[0] != "http://localhost:5173" ||
		cfg.CORSOrigins[1] != "https://hub.example.com" {
		t.Fatalf("CORSOrigins = %v", cfg.CORSOrigins)
	}
	if cfg.PollInterval != 30*time.Second || cfg.RequestTimeout != 5*time.Second {
		t.Fatalf("timeouts = %v / %v", cfg.PollInterval, cfg.RequestTimeout)
	}
}

func TestLoadRejectsInvalidDurations(t *testing.T) {
	t.Setenv("HUB_POLL_INTERVAL", "0s")
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted zero HUB_POLL_INTERVAL")
	}
	t.Setenv("HUB_POLL_INTERVAL", "")
	t.Setenv("HUB_REQUEST_TIMEOUT", "not-a-duration")
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted invalid HUB_REQUEST_TIMEOUT")
	}
}
