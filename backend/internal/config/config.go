package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultAddr = "0.0.0.0:8080"

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr              string
	DataDir           string
	DBPath            string
	EncryptionKey     string
	EncryptionKeyFile string
	CORSOrigins       []string
	StaticDir         string
	PollInterval      time.Duration
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	addr := strings.TrimSpace(os.Getenv("HUB_ADDR"))
	if addr == "" {
		addr = defaultAddr
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return Config{}, fmt.Errorf("invalid HUB_ADDR %q: %w", addr, err)
	}

	dataDir := envOr("HUB_DATA_DIR", "./data")
	cfg := Config{
		Addr:              addr,
		DataDir:           dataDir,
		DBPath:            envOr("HUB_DB_PATH", filepath.Join(dataDir, "multica-hub.db")),
		EncryptionKey:     strings.TrimSpace(os.Getenv("HUB_ENCRYPTION_KEY")),
		EncryptionKeyFile: strings.TrimSpace(os.Getenv("HUB_ENCRYPTION_KEY_FILE")),
		CORSOrigins:       splitCSV(envOr("HUB_CORS_ORIGINS", "*")),
		StaticDir:         strings.TrimSpace(os.Getenv("HUB_STATIC_DIR")),
		PollInterval:      time.Minute,
	}
	if cfg.EncryptionKeyFile == "" {
		cfg.EncryptionKeyFile = filepath.Join(dataDir, "master.key")
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_POLL_INTERVAL")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("HUB_POLL_INTERVAL must be a positive duration, got %q", raw)
		}
		cfg.PollInterval = parsed
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	return origins
}
