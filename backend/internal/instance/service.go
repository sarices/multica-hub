package instance

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	hubcrypto "github.com/sarices/multica-hub/backend/internal/crypto"
	"github.com/sarices/multica-hub/backend/internal/id"
	"github.com/sarices/multica-hub/backend/internal/netguard"
)

const (
	defaultDBPort    = 5432
	defaultDBSSLMode = "prefer"
	maxNameLength    = 100
	maxURLLength     = 2048
	maxSecretLength  = 8192
	maxVersionLength = 64
)

var validSSLModes = map[string]struct{}{
	"disable":     {},
	"allow":       {},
	"prefer":      {},
	"require":     {},
	"verify-ca":   {},
	"verify-full": {},
}

// Service implements instance registry business logic: validation, encryption
// at rest, and sanitized views for the HTTP layer.
type Service struct {
	store        *Store
	cipher       *hubcrypto.Cipher
	now          func() time.Time
	validateHost func(ctx context.Context, host string) error
}

// Option configures an instance Service.
type Option func(*Service)

// WithLookupIP overrides the DNS resolver used when validating API URL hosts.
func WithLookupIP(lookup netguard.LookupIPFunc) Option {
	return func(s *Service) {
		s.validateHost = func(ctx context.Context, host string) error {
			return netguard.ValidateHost(ctx, lookup, host)
		}
	}
}

// WithHostValidator overrides API URL host validation. It is intended for
// tests that register loopback test servers.
func WithHostValidator(validate func(ctx context.Context, host string) error) Option {
	return func(s *Service) {
		if validate != nil {
			s.validateHost = validate
		}
	}
}

// NewService creates an instance Service. By default API URLs must resolve to
// public addresses.
func NewService(store *Store, cipher *hubcrypto.Cipher, opts ...Option) *Service {
	s := &Service{
		store:  store,
		cipher: cipher,
		now:    func() time.Time { return time.Now().UTC() },
		validateHost: func(ctx context.Context, host string) error {
			return netguard.ValidateHost(ctx, netguard.DefaultLookupIP, host)
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// secretAAD binds a ciphertext to its instance id and field name.
func secretAAD(instanceID, field string) []byte {
	return []byte("multica-hub:instance:" + instanceID + ":" + field)
}

func normalizeName(raw string) (string, string) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", "is required"
	}
	if utf8.RuneCountInString(value) > maxNameLength {
		return "", fmt.Sprintf("must be at most %d characters", maxNameLength)
	}
	return value, ""
}

func normalizeAPIURL(raw string) (string, string) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", "is required"
	}
	if len(value) > maxURLLength {
		return "", fmt.Sprintf("must be at most %d characters", maxURLLength)
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", "must be a valid http(s) URL"
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", "must use http or https"
	}
	if parsed.User != nil {
		return "", "must not include credentials"
	}
	if parsed.RawQuery != "" {
		return "", "must not include a query string"
	}
	if parsed.Fragment != "" {
		return "", "must not include a fragment"
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed.String(), ""
}

// validateAPIURLHost rejects API URLs that point at loopback, private,
// link-local, multicast or reserved addresses. The returned reason is
// deliberately generic so it does not disclose resolved internal addresses.
func (s *Service) validateAPIURLHost(ctx context.Context, rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return "must be a valid http(s) URL"
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.validateHost(lookupCtx, parsed.Hostname()); err != nil {
		return "must resolve to a public address"
	}
	return ""
}

func normalizeRequiredText(field, raw string, maxLength int) (string, string) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", "is required"
	}
	if utf8.RuneCountInString(value) > maxLength {
		return "", fmt.Sprintf("must be at most %d characters", maxLength)
	}
	return value, ""
}

func normalizeDBPort(port int) (int, string) {
	if port == 0 {
		return defaultDBPort, ""
	}
	if port < 1 || port > 65535 {
		return 0, "must be between 1 and 65535"
	}
	return port, ""
}

func normalizeDBSSLMode(raw string) (string, string) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return defaultDBSSLMode, ""
	}
	if _, ok := validSSLModes[value]; !ok {
		return "", "must be one of disable, allow, prefer, require, verify-ca, verify-full"
	}
	return value, ""
}

func normalizeVersion(raw string) (string, string) {
	value := strings.TrimSpace(raw)
	if utf8.RuneCountInString(value) > maxVersionLength {
		return "", fmt.Sprintf("must be at most %d characters", maxVersionLength)
	}
	return value, ""
}

func validateSecretLength(value string) string {
	if utf8.RuneCountInString(value) > maxSecretLength {
		return fmt.Sprintf("must be at most %d characters", maxSecretLength)
	}
	return ""
}

// Create validates the payload, encrypts secrets and inserts the instance.
func (s *Service) Create(ctx context.Context, in CreateInput) (*View, error) {
	fields := make(map[string]string)

	name, reason := normalizeName(in.Name)
	if reason != "" {
		fields["name"] = reason
	}
	apiURL, reason := normalizeAPIURL(in.APIURL)
	if reason != "" {
		fields["api_url"] = reason
	} else if reason := s.validateAPIURLHost(ctx, apiURL); reason != "" {
		fields["api_url"] = reason
	}

	ownerPAT := strings.TrimSpace(in.OwnerPAT)
	if ownerPAT == "" {
		fields["owner_pat"] = "is required"
	} else if reason := validateSecretLength(ownerPAT); reason != "" {
		fields["owner_pat"] = reason
	}

	dbHost, reason := normalizeRequiredText("db_host", in.DBHost, 255)
	if reason != "" {
		fields["db_host"] = reason
	}
	dbPort, reason := normalizeDBPort(in.DBPort)
	if reason != "" {
		fields["db_port"] = reason
	}
	dbName, reason := normalizeRequiredText("db_name", in.DBName, 128)
	if reason != "" {
		fields["db_name"] = reason
	}
	dbUser, reason := normalizeRequiredText("db_user", in.DBUser, 128)
	if reason != "" {
		fields["db_user"] = reason
	}
	if reason := validateSecretLength(in.DBPassword); reason != "" {
		fields["db_password"] = reason
	}
	dbSSLMode, reason := normalizeDBSSLMode(in.DBSSLMode)
	if reason != "" {
		fields["db_sslmode"] = reason
	}
	version, reason := normalizeVersion(in.Version)
	if reason != "" {
		fields["version"] = reason
	}

	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}

	instanceID, err := id.NewUUID()
	if err != nil {
		return nil, err
	}
	encryptedPAT, err := s.cipher.Encrypt(ownerPAT, secretAAD(instanceID, "owner_pat"))
	if err != nil {
		return nil, fmt.Errorf("encrypt owner_pat: %w", err)
	}
	encryptedDBPassword, err := s.cipher.Encrypt(in.DBPassword, secretAAD(instanceID, "db_password"))
	if err != nil {
		return nil, fmt.Errorf("encrypt db_password: %w", err)
	}

	now := s.now()
	inst := &Instance{
		ID:                   instanceID,
		Name:                 name,
		APIURL:               apiURL,
		OwnerPATCiphertext:   encryptedPAT,
		DBHost:               dbHost,
		DBPort:               dbPort,
		DBName:               dbName,
		DBUser:               dbUser,
		DBPasswordCiphertext: encryptedDBPassword,
		DBSSLMode:            dbSSLMode,
		Version:              version,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := s.store.Create(ctx, inst); err != nil {
		return nil, err
	}
	view := inst.View()
	return &view, nil
}

// Get returns the sanitized view of a single instance.
func (s *Service) Get(ctx context.Context, instanceID string) (*View, error) {
	inst, err := s.store.Get(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	view := inst.View()
	return &view, nil
}

// List returns sanitized views of all registered instances.
func (s *Service) List(ctx context.Context) ([]View, error) {
	instances, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(instances))
	for i := range instances {
		views = append(views, instances[i].View())
	}
	return views, nil
}

// Update applies a partial update. Stored secrets are preserved unless a
// non-empty replacement is supplied.
func (s *Service) Update(ctx context.Context, instanceID string, in UpdateInput) (*View, error) {
	inst, err := s.store.Get(ctx, instanceID)
	if err != nil {
		return nil, err
	}

	fields := make(map[string]string)
	if in.Name != nil {
		name, reason := normalizeName(*in.Name)
		if reason != "" {
			fields["name"] = reason
		} else {
			inst.Name = name
		}
	}
	if in.APIURL != nil {
		apiURL, reason := normalizeAPIURL(*in.APIURL)
		if reason != "" {
			fields["api_url"] = reason
		} else if reason := s.validateAPIURLHost(ctx, apiURL); reason != "" {
			fields["api_url"] = reason
		} else {
			inst.APIURL = apiURL
		}
	}
	if in.DBHost != nil {
		dbHost, reason := normalizeRequiredText("db_host", *in.DBHost, 255)
		if reason != "" {
			fields["db_host"] = reason
		} else {
			inst.DBHost = dbHost
		}
	}
	if in.DBPort != nil {
		dbPort, reason := normalizeDBPort(*in.DBPort)
		if reason != "" {
			fields["db_port"] = reason
		} else {
			inst.DBPort = dbPort
		}
	}
	if in.DBName != nil {
		dbName, reason := normalizeRequiredText("db_name", *in.DBName, 128)
		if reason != "" {
			fields["db_name"] = reason
		} else {
			inst.DBName = dbName
		}
	}
	if in.DBUser != nil {
		dbUser, reason := normalizeRequiredText("db_user", *in.DBUser, 128)
		if reason != "" {
			fields["db_user"] = reason
		} else {
			inst.DBUser = dbUser
		}
	}
	if in.DBSSLMode != nil {
		dbSSLMode, reason := normalizeDBSSLMode(*in.DBSSLMode)
		if reason != "" {
			fields["db_sslmode"] = reason
		} else {
			inst.DBSSLMode = dbSSLMode
		}
	}
	if in.Version != nil {
		version, reason := normalizeVersion(*in.Version)
		if reason != "" {
			fields["version"] = reason
		} else {
			inst.Version = version
		}
	}

	ownerPAT := ""
	if in.OwnerPAT != nil {
		ownerPAT = strings.TrimSpace(*in.OwnerPAT)
		if reason := validateSecretLength(ownerPAT); reason != "" {
			fields["owner_pat"] = reason
		}
	}
	dbPassword := ""
	if in.DBPassword != nil {
		dbPassword = *in.DBPassword
		if reason := validateSecretLength(dbPassword); reason != "" {
			fields["db_password"] = reason
		}
	}
	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}

	if ownerPAT != "" {
		encryptedPAT, err := s.cipher.Encrypt(ownerPAT, secretAAD(inst.ID, "owner_pat"))
		if err != nil {
			return nil, fmt.Errorf("encrypt owner_pat: %w", err)
		}
		inst.OwnerPATCiphertext = encryptedPAT
	}
	if dbPassword != "" {
		encryptedDBPassword, err := s.cipher.Encrypt(dbPassword, secretAAD(inst.ID, "db_password"))
		if err != nil {
			return nil, fmt.Errorf("encrypt db_password: %w", err)
		}
		inst.DBPasswordCiphertext = encryptedDBPassword
	}

	inst.UpdatedAt = s.now()
	if err := s.store.Update(ctx, inst); err != nil {
		return nil, err
	}
	view := inst.View()
	return &view, nil
}

// UpdateVersion stores a detected Multica version (used by version detection).
func (s *Service) UpdateVersion(ctx context.Context, instanceID, version string) (*View, error) {
	normalized, reason := normalizeVersion(version)
	if reason != "" {
		return nil, &ValidationError{Fields: map[string]string{"version": reason}}
	}
	return s.Update(ctx, instanceID, UpdateInput{Version: &normalized})
}

// Delete removes an instance from the registry.
func (s *Service) Delete(ctx context.Context, instanceID string) error {
	return s.store.Delete(ctx, instanceID)
}

// Credentials decrypts an instance's write-only secrets for in-process backend
// consumers only (Multica API client, DB version detection). This method is
// intentionally not exposed over HTTP.
func (s *Service) Credentials(ctx context.Context, instanceID string) (Credentials, error) {
	inst, err := s.store.Get(ctx, instanceID)
	if err != nil {
		return Credentials{}, err
	}
	ownerPAT, err := s.cipher.Decrypt(inst.OwnerPATCiphertext, secretAAD(inst.ID, "owner_pat"))
	if err != nil {
		return Credentials{}, fmt.Errorf("decrypt owner_pat: %w", err)
	}
	dbPassword, err := s.cipher.Decrypt(inst.DBPasswordCiphertext, secretAAD(inst.ID, "db_password"))
	if err != nil {
		return Credentials{}, fmt.Errorf("decrypt db_password: %w", err)
	}
	return Credentials{OwnerPAT: ownerPAT, DBPassword: dbPassword}, nil
}
