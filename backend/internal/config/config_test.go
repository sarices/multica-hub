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
		"HUB_POLL_INTERVAL", "HUB_REQUEST_TIMEOUT", "HUB_DEMO_MODE", "HUB_AUTH_TOKEN",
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
	if cfg.DemoMode {
		t.Fatalf("DemoMode = true, want false by default")
	}
	if cfg.AuthToken != "" {
		t.Fatalf("AuthToken = %q, want empty by default", cfg.AuthToken)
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
	t.Setenv("HUB_DEMO_MODE", "true")
	t.Setenv("HUB_AUTH_TOKEN", "  test-token  ")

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
	if !cfg.DemoMode {
		t.Fatalf("DemoMode = false, want true")
	}
	if cfg.AuthToken != "test-token" {
		t.Fatalf("AuthToken = %q, want test-token", cfg.AuthToken)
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

func TestLoadRejectsInvalidDemoMode(t *testing.T) {
	t.Setenv("HUB_DEMO_MODE", "maybe")
	if _, err := Load(); err == nil {
		t.Fatal("Load() accepted invalid HUB_DEMO_MODE")
	}
}

func clearAlertEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"HUB_STALE_TASK_THRESHOLD", "HUB_PUBLIC_URL",
		"HUB_ALERT_SIDE_CHAT_INSTANCE_ID", "HUB_ALERT_SIDE_CHAT_WORKSPACE_ID",
		"HUB_ALERT_SIDE_CHAT_AGENT_ID", "HUB_ALERT_SIDE_CHAT_SESSION_ID",
		"HUB_ALERT_SIDE_CHAT_TITLE",
		"HUB_ALERT_EMAIL_TO", "HUB_ALERT_EMAIL_FROM", "HUB_ALERT_EMAIL_SUBJECT_PREFIX",
		"HUB_ALERT_RESEND_API_KEY", "HUB_ALERT_RESEND_BASE_URL",
		"HUB_ALERT_SMTP_HOST", "HUB_ALERT_SMTP_PORT", "HUB_ALERT_SMTP_USERNAME",
		"HUB_ALERT_SMTP_PASSWORD", "HUB_ALERT_SMTP_TLS", "HUB_ALERT_MAX_ATTEMPTS",
		"HUB_ALERT_DISABLED_INSTANCES",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadAlertDefaults(t *testing.T) {
	clearAlertEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.StaleTaskThreshold != 24*time.Hour {
		t.Fatalf("StaleTaskThreshold = %v, want 24h", cfg.StaleTaskThreshold)
	}
	if cfg.Alerts.SideChat.Enabled() || cfg.Alerts.Email.Enabled() {
		t.Fatalf("alerts should be disabled by default: %+v", cfg.Alerts)
	}
	if cfg.Alerts.SideChat.Title != "Multica Hub 告警" {
		t.Fatalf("side chat title = %q", cfg.Alerts.SideChat.Title)
	}
	if cfg.Alerts.Email.SubjectPrefix != "[Multica Hub]" {
		t.Fatalf("email subject prefix = %q", cfg.Alerts.Email.SubjectPrefix)
	}
	if cfg.Alerts.MaxAttempts != 5 {
		t.Fatalf("MaxAttempts = %d, want 5", cfg.Alerts.MaxAttempts)
	}
	if len(cfg.Alerts.DisabledInstances) != 0 {
		t.Fatalf("DisabledInstances = %v, want empty", cfg.Alerts.DisabledInstances)
	}
}

func TestLoadAlertCustomSettings(t *testing.T) {
	clearAlertEnv(t)
	t.Setenv("HUB_STALE_TASK_THRESHOLD", "12h")
	t.Setenv("HUB_PUBLIC_URL", "https://hub.example.com/")
	t.Setenv("HUB_ALERT_SIDE_CHAT_INSTANCE_ID", "inst-1")
	t.Setenv("HUB_ALERT_SIDE_CHAT_WORKSPACE_ID", "ws-1")
	t.Setenv("HUB_ALERT_SIDE_CHAT_AGENT_ID", "agent-1")
	t.Setenv("HUB_ALERT_SIDE_CHAT_SESSION_ID", "sess-1")
	t.Setenv("HUB_ALERT_SIDE_CHAT_TITLE", "告警群")
	t.Setenv("HUB_ALERT_EMAIL_TO", "a@example.com, b@example.com")
	t.Setenv("HUB_ALERT_EMAIL_FROM", "no-reply@example.com")
	t.Setenv("HUB_ALERT_RESEND_API_KEY", "re_test")
	t.Setenv("HUB_ALERT_MAX_ATTEMPTS", "3")
	t.Setenv("HUB_ALERT_DISABLED_INSTANCES", " atelier-demo , inst-123 ,, ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.StaleTaskThreshold != 12*time.Hour {
		t.Fatalf("StaleTaskThreshold = %v", cfg.StaleTaskThreshold)
	}
	if !cfg.Alerts.SideChat.Complete() || cfg.Alerts.SideChat.SessionID != "sess-1" || cfg.Alerts.SideChat.Title != "告警群" {
		t.Fatalf("side chat = %+v", cfg.Alerts.SideChat)
	}
	if !cfg.Alerts.Email.Enabled() || cfg.Alerts.Email.Provider() != "resend" {
		t.Fatalf("email = %+v", cfg.Alerts.Email)
	}
	if len(cfg.Alerts.Email.To) != 2 || cfg.Alerts.Email.To[1] != "b@example.com" {
		t.Fatalf("email recipients = %v", cfg.Alerts.Email.To)
	}
	if cfg.Alerts.MaxAttempts != 3 || cfg.Alerts.Timeout != cfg.RequestTimeout {
		t.Fatalf("alerts = %+v", cfg.Alerts)
	}
	if len(cfg.Alerts.DisabledInstances) != 2 ||
		cfg.Alerts.DisabledInstances[0] != "atelier-demo" ||
		cfg.Alerts.DisabledInstances[1] != "inst-123" {
		t.Fatalf("DisabledInstances = %v", cfg.Alerts.DisabledInstances)
	}
}

func TestLoadAlertValidation(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{name: "invalid stale threshold", env: map[string]string{"HUB_STALE_TASK_THRESHOLD": "0s"}},
		{name: "partial side chat", env: map[string]string{"HUB_ALERT_SIDE_CHAT_INSTANCE_ID": "inst-1"}},
		{name: "invalid public url", env: map[string]string{"HUB_PUBLIC_URL": "ftp://hub"}},
		{name: "email without from", env: map[string]string{"HUB_ALERT_EMAIL_TO": "a@example.com", "HUB_ALERT_RESEND_API_KEY": "re_k"}},
		{name: "email invalid recipient", env: map[string]string{"HUB_ALERT_EMAIL_TO": "not-an-email", "HUB_ALERT_EMAIL_FROM": "no-reply@example.com", "HUB_ALERT_RESEND_API_KEY": "re_k"}},
		{name: "email without provider", env: map[string]string{"HUB_ALERT_EMAIL_TO": "a@example.com", "HUB_ALERT_EMAIL_FROM": "no-reply@example.com"}},
		{name: "email invalid smtp tls", env: map[string]string{"HUB_ALERT_EMAIL_TO": "a@example.com", "HUB_ALERT_EMAIL_FROM": "no-reply@example.com", "HUB_ALERT_SMTP_HOST": "smtp.example.com", "HUB_ALERT_SMTP_TLS": "bogus"}},
		{name: "email header injection", env: map[string]string{"HUB_ALERT_EMAIL_TO": "a@example.com", "HUB_ALERT_EMAIL_FROM": "no-reply@example.com\r\nBcc: x@y.com", "HUB_ALERT_RESEND_API_KEY": "re_k"}},
		{name: "invalid max attempts", env: map[string]string{"HUB_ALERT_MAX_ATTEMPTS": "0"}},
		{name: "invalid resend base url", env: map[string]string{"HUB_ALERT_EMAIL_TO": "a@example.com", "HUB_ALERT_EMAIL_FROM": "no-reply@example.com", "HUB_ALERT_RESEND_API_KEY": "re_k", "HUB_ALERT_RESEND_BASE_URL": "not-a-url"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearAlertEnv(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			if _, err := Load(); err == nil {
				t.Fatalf("Load() accepted invalid config %s", tc.name)
			}
		})
	}
}
