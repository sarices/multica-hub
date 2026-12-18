package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const defaultAddr = "0.0.0.0:8080"

// DefaultStaleTaskThreshold marks in_progress/blocked tasks as stuck after 24h.
const DefaultStaleTaskThreshold = 24 * time.Hour

const (
	// DefaultAuthMaxFailures is the number of consecutive failed logins from
	// one client IP before that IP is locked.
	DefaultAuthMaxFailures = 5
	// DefaultAuthLockDuration is how long a locked client IP stays rejected.
	DefaultAuthLockDuration = 15 * time.Minute
	// DefaultAuthFailureWindow is the idle window after which consecutive
	// failed logins are counted from zero again.
	DefaultAuthFailureWindow = 15 * time.Minute
	// DefaultAuditRetentionDays is how many days audit log rows are kept.
	DefaultAuditRetentionDays = 90
	// DefaultAuditCleanupInterval is how often expired audit rows are purged.
	DefaultAuditCleanupInterval = 24 * time.Hour
)

// AuthLockoutConfig tunes per-IP login failure lockout.
type AuthLockoutConfig struct {
	MaxFailures    int
	Duration       time.Duration
	FailureWindow  time.Duration
	TrustedProxies []netip.Prefix
	Allowlist      []netip.Prefix
}

// SideChatConfig configures the Multica chat channel used for alert delivery.
type SideChatConfig struct {
	InstanceID  string
	WorkspaceID string
	AgentID     string
	SessionID   string
	Title       string
}

// Enabled reports whether any side-chat setting is present.
func (c SideChatConfig) Enabled() bool {
	return c.InstanceID != "" || c.WorkspaceID != "" || c.AgentID != "" || c.SessionID != ""
}

// Complete reports whether the side-chat channel has all required settings.
func (c SideChatConfig) Complete() bool {
	return c.InstanceID != "" && c.WorkspaceID != "" && c.AgentID != ""
}

// EmailConfig configures the alert email channel. Resend takes precedence over
// SMTP when both are configured.
type EmailConfig struct {
	To            []string
	From          string
	SubjectPrefix string
	ResendAPIKey  string
	ResendBaseURL string
	SMTPHost      string
	SMTPPort      int
	SMTPUsername  string
	SMTPPassword  string
	SMTPTLS       string
}

// Enabled reports whether email delivery is configured.
func (c EmailConfig) Enabled() bool { return len(c.To) > 0 }

// Provider returns the active email transport name.
func (c EmailConfig) Provider() string {
	switch {
	case c.ResendAPIKey != "":
		return "resend"
	case c.SMTPHost != "":
		return "smtp"
	default:
		return ""
	}
}

// AlertConfig tunes anomaly notifications.
type AlertConfig struct {
	SideChat    SideChatConfig
	Email       EmailConfig
	PublicURL   string
	MaxAttempts int
	Timeout     time.Duration
	// DisabledInstances force-disables every alert for the named instances.
	// Entries may be instance IDs or instance names.
	DisabledInstances []string
}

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
	RequestTimeout    time.Duration
	// DemoMode is the effective demo mode: it is only true when both
	// HUB_DEMO_MODE and HUB_ALLOW_DEMO_MODE are true.
	DemoMode bool
	// DemoModeRequested records the raw HUB_DEMO_MODE value so startup can
	// warn when it was ignored because HUB_ALLOW_DEMO_MODE was not enabled.
	DemoModeRequested    bool
	AuthToken            string
	AuthLockout          AuthLockoutConfig
	AuditRetention       time.Duration
	AuditCleanupInterval time.Duration
	StaleTaskThreshold   time.Duration
	Alerts               AlertConfig
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	addr := envOr("HUB_ADDR", defaultAddr)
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
		CORSOrigins:       splitCSV(os.Getenv("HUB_CORS_ORIGINS")),
		StaticDir:         strings.TrimSpace(os.Getenv("HUB_STATIC_DIR")),
		PollInterval:      60 * time.Second,
		RequestTimeout:    15 * time.Second,
		AuthToken:         strings.TrimSpace(os.Getenv("HUB_AUTH_TOKEN")),
		AuthLockout: AuthLockoutConfig{
			MaxFailures:   DefaultAuthMaxFailures,
			Duration:      DefaultAuthLockDuration,
			FailureWindow: DefaultAuthFailureWindow,
		},
		AuditRetention:       time.Duration(DefaultAuditRetentionDays) * 24 * time.Hour,
		AuditCleanupInterval: DefaultAuditCleanupInterval,
		StaleTaskThreshold:   DefaultStaleTaskThreshold,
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
	if raw := strings.TrimSpace(os.Getenv("HUB_REQUEST_TIMEOUT")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("HUB_REQUEST_TIMEOUT must be a positive duration, got %q", raw)
		}
		cfg.RequestTimeout = parsed
	}
	demoRequested, err := parseBoolEnv("HUB_DEMO_MODE")
	if err != nil {
		return Config{}, err
	}
	allowDemo, err := parseBoolEnv("HUB_ALLOW_DEMO_MODE")
	if err != nil {
		return Config{}, err
	}
	cfg.DemoModeRequested = demoRequested
	cfg.DemoMode = demoRequested && allowDemo
	if raw := strings.TrimSpace(os.Getenv("HUB_STALE_TASK_THRESHOLD")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("HUB_STALE_TASK_THRESHOLD must be a positive duration, got %q", raw)
		}
		cfg.StaleTaskThreshold = parsed
	}
	authLockout, err := loadAuthLockoutConfig(cfg.AuthLockout)
	if err != nil {
		return Config{}, err
	}
	cfg.AuthLockout = authLockout
	if raw := strings.TrimSpace(os.Getenv("HUB_AUDIT_RETENTION_DAYS")); raw != "" {
		days, err := strconv.Atoi(raw)
		if err != nil || days <= 0 {
			return Config{}, fmt.Errorf("HUB_AUDIT_RETENTION_DAYS must be a positive integer, got %q", raw)
		}
		cfg.AuditRetention = time.Duration(days) * 24 * time.Hour
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_AUDIT_CLEANUP_INTERVAL")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return Config{}, fmt.Errorf("HUB_AUDIT_CLEANUP_INTERVAL must be a positive duration, got %q", raw)
		}
		cfg.AuditCleanupInterval = parsed
	}
	alerts, err := loadAlertConfig()
	if err != nil {
		return Config{}, err
	}
	alerts.Timeout = cfg.RequestTimeout
	cfg.Alerts = alerts
	if cfg.DBPath == "" {
		return Config{}, fmt.Errorf("HUB_DB_PATH must not be empty")
	}
	return cfg, nil
}

func loadAuthLockoutConfig(base AuthLockoutConfig) (AuthLockoutConfig, error) {
	out := base
	if raw := strings.TrimSpace(os.Getenv("HUB_AUTH_LOCKOUT_MAX_FAILURES")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return AuthLockoutConfig{}, fmt.Errorf("HUB_AUTH_LOCKOUT_MAX_FAILURES must be a positive integer, got %q", raw)
		}
		out.MaxFailures = n
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_AUTH_LOCKOUT_DURATION")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return AuthLockoutConfig{}, fmt.Errorf("HUB_AUTH_LOCKOUT_DURATION must be a positive duration, got %q", raw)
		}
		out.Duration = parsed
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_AUTH_LOCKOUT_WINDOW")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return AuthLockoutConfig{}, fmt.Errorf("HUB_AUTH_LOCKOUT_WINDOW must be a positive duration, got %q", raw)
		}
		out.FailureWindow = parsed
	}
	trusted, err := parseIPPrefixes(os.Getenv("HUB_TRUSTED_PROXIES"))
	if err != nil {
		return AuthLockoutConfig{}, fmt.Errorf("HUB_TRUSTED_PROXIES: %w", err)
	}
	out.TrustedProxies = trusted
	allowlist, err := parseIPPrefixes(os.Getenv("HUB_AUTH_LOCKOUT_ALLOWLIST"))
	if err != nil {
		return AuthLockoutConfig{}, fmt.Errorf("HUB_AUTH_LOCKOUT_ALLOWLIST: %w", err)
	}
	out.Allowlist = allowlist
	return out, nil
}

func parseIPPrefixes(raw string) ([]netip.Prefix, error) {
	parts := splitCSV(raw)
	if len(parts) == 0 {
		return nil, nil
	}
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		if strings.Contains(part, "/") {
			prefix, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q", part)
			}
			out = append(out, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("invalid IP address %q", part)
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

func loadAlertConfig() (AlertConfig, error) {
	out := AlertConfig{
		SideChat: SideChatConfig{
			InstanceID:  strings.TrimSpace(os.Getenv("HUB_ALERT_SIDE_CHAT_INSTANCE_ID")),
			WorkspaceID: strings.TrimSpace(os.Getenv("HUB_ALERT_SIDE_CHAT_WORKSPACE_ID")),
			AgentID:     strings.TrimSpace(os.Getenv("HUB_ALERT_SIDE_CHAT_AGENT_ID")),
			SessionID:   strings.TrimSpace(os.Getenv("HUB_ALERT_SIDE_CHAT_SESSION_ID")),
			Title:       envOr("HUB_ALERT_SIDE_CHAT_TITLE", "Multica Hub 告警"),
		},
		Email: EmailConfig{
			To:            splitCSV(os.Getenv("HUB_ALERT_EMAIL_TO")),
			From:          strings.TrimSpace(os.Getenv("HUB_ALERT_EMAIL_FROM")),
			SubjectPrefix: envOr("HUB_ALERT_EMAIL_SUBJECT_PREFIX", "[Multica Hub]"),
			ResendAPIKey:  strings.TrimSpace(os.Getenv("HUB_ALERT_RESEND_API_KEY")),
			ResendBaseURL: envOr("HUB_ALERT_RESEND_BASE_URL", "https://api.resend.com"),
			SMTPHost:      strings.TrimSpace(os.Getenv("HUB_ALERT_SMTP_HOST")),
			SMTPPort:      587,
			SMTPUsername:  strings.TrimSpace(os.Getenv("HUB_ALERT_SMTP_USERNAME")),
			SMTPPassword:  os.Getenv("HUB_ALERT_SMTP_PASSWORD"),
			SMTPTLS:       envOr("HUB_ALERT_SMTP_TLS", "starttls"),
		},
		PublicURL:         strings.TrimSpace(os.Getenv("HUB_PUBLIC_URL")),
		MaxAttempts:       5,
		DisabledInstances: splitCSV(os.Getenv("HUB_ALERT_DISABLED_INSTANCES")),
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_ALERT_MAX_ATTEMPTS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return AlertConfig{}, fmt.Errorf("HUB_ALERT_MAX_ATTEMPTS must be a positive integer, got %q", raw)
		}
		out.MaxAttempts = n
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_ALERT_SMTP_PORT")); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return AlertConfig{}, fmt.Errorf("HUB_ALERT_SMTP_PORT must be a TCP port, got %q", raw)
		}
		out.Email.SMTPPort = port
	}

	if out.SideChat.Enabled() && !out.SideChat.Complete() {
		return AlertConfig{}, fmt.Errorf("side chat alerts require HUB_ALERT_SIDE_CHAT_INSTANCE_ID, HUB_ALERT_SIDE_CHAT_WORKSPACE_ID and HUB_ALERT_SIDE_CHAT_AGENT_ID")
	}
	if out.PublicURL != "" {
		u, err := url.Parse(out.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return AlertConfig{}, fmt.Errorf("HUB_PUBLIC_URL must be an http or https URL")
		}
	}

	if err := validateEmailConfig(&out.Email); err != nil {
		return AlertConfig{}, err
	}
	return out, nil
}

func validateEmailConfig(cfg *EmailConfig) error {
	if cfg.SubjectPrefix == "" {
		cfg.SubjectPrefix = "[Multica Hub]"
	}
	if hasHeaderBreak(cfg.SubjectPrefix) || hasHeaderBreak(cfg.From) {
		return fmt.Errorf("email settings must not contain CR or LF")
	}
	if cfg.ResendBaseURL != "" {
		u, err := url.Parse(cfg.ResendBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("HUB_ALERT_RESEND_BASE_URL must be an http or https URL")
		}
	}
	if !cfg.Enabled() {
		return nil
	}
	if cfg.From == "" {
		return fmt.Errorf("HUB_ALERT_EMAIL_FROM is required when HUB_ALERT_EMAIL_TO is set")
	}
	if _, err := mail.ParseAddress(cfg.From); err != nil {
		return fmt.Errorf("HUB_ALERT_EMAIL_FROM is not a valid email address")
	}
	for i, recipient := range cfg.To {
		addr, err := mail.ParseAddress(recipient)
		if err != nil || addr.Address != recipient {
			return fmt.Errorf("HUB_ALERT_EMAIL_TO entry %d is not a valid email address", i+1)
		}
	}
	switch cfg.Provider() {
	case "resend":
	case "smtp":
		switch cfg.SMTPTLS {
		case "starttls", "tls", "none":
		default:
			return fmt.Errorf("HUB_ALERT_SMTP_TLS must be one of starttls, tls, none")
		}
		if cfg.SMTPPort < 1 || cfg.SMTPPort > 65535 {
			return fmt.Errorf("HUB_ALERT_SMTP_PORT must be a TCP port")
		}
	default:
		return fmt.Errorf("email alerts require HUB_ALERT_RESEND_API_KEY or HUB_ALERT_SMTP_HOST")
	}
	return nil
}

func hasHeaderBreak(value string) bool {
	return strings.ContainsAny(value, "\r\n")
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func parseBoolEnv(key string) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return false, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false, got %q", key, raw)
	}
	return parsed, nil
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
