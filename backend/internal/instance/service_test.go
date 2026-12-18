package instance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hubcrypto "github.com/sarices/multica-hub/backend/internal/crypto"
	"github.com/sarices/multica-hub/backend/internal/database"
)

const (
	testPAT        = "mca_pat_9f8e7d6c5b4a3210-super-secret"
	testDBPassword = "db-p@ssw0rd-very-secret-9876"
)

type testEnv struct {
	db      *sql.DB
	store   *Store
	service *Service
	dbPath  string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "hub.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("database.Migrate: %v", err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(200 - i)
	}
	cipher, err := hubcrypto.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	store := NewStore(db)
	service := NewService(store, cipher, WithLookupIP(func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "internal.test":
			return []netip.Addr{netip.MustParseAddr("10.0.0.8")}, nil
		case "metadata.test":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "multica.example.com", "public.example.com":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		default:
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
	}))
	return &testEnv{db: db, store: store, service: service, dbPath: dbPath}
}

func validCreateInput() CreateInput {
	return CreateInput{
		Name:       "atelier-demo",
		APIURL:     "http://100.79.24.69:8080/",
		OwnerPAT:   testPAT,
		DBHost:     "127.0.0.1",
		DBPort:     5432,
		DBName:     "multica",
		DBUser:     "multica",
		DBPassword: testDBPassword,
		DBSSLMode:  "disable",
		Version:    "v0.16.0",
	}
}

func TestCreateStoresEncryptedSecretsAtRest(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	view, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !view.HasOwnerPAT || !view.HasDBPassword {
		t.Fatalf("expected secret presence flags, got %+v", view)
	}
	if view.APIURL != "http://100.79.24.69:8080" {
		t.Fatalf("APIURL = %q, want trailing slash trimmed", view.APIURL)
	}

	var patCiphertext, dbPasswordCiphertext string
	err = env.db.QueryRow(
		`SELECT owner_pat_ciphertext, db_password_ciphertext FROM instances WHERE id = ?`, view.ID,
	).Scan(&patCiphertext, &dbPasswordCiphertext)
	if err != nil {
		t.Fatalf("query raw row: %v", err)
	}
	if patCiphertext == "" || patCiphertext == testPAT || strings.Contains(patCiphertext, testPAT) {
		t.Fatalf("owner PAT is not encrypted at rest: %q", patCiphertext)
	}
	if dbPasswordCiphertext == "" || dbPasswordCiphertext == testDBPassword || strings.Contains(dbPasswordCiphertext, testDBPassword) {
		t.Fatalf("DB password is not encrypted at rest: %q", dbPasswordCiphertext)
	}
	if !strings.HasPrefix(patCiphertext, "v1:") || !strings.HasPrefix(dbPasswordCiphertext, "v1:") {
		t.Fatalf("ciphertexts missing version prefix: %q / %q", patCiphertext, dbPasswordCiphertext)
	}
	if patCiphertext == dbPasswordCiphertext {
		t.Fatal("distinct secrets must not share ciphertext")
	}

	// Raw database files must not contain either plaintext secret.
	for _, path := range []string{env.dbPath, env.dbPath + "-wal", env.dbPath + "-shm"} {
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			t.Fatalf("read db file %s: %v", path, err)
		}
		if strings.Contains(string(data), testPAT) {
			t.Fatalf("plaintext owner PAT found in %s", path)
		}
		if strings.Contains(string(data), testDBPassword) {
			t.Fatalf("plaintext DB password found in %s", path)
		}
	}

	// Sanitized view must not serialize secrets.
	payload, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	if strings.Contains(string(payload), testPAT) || strings.Contains(string(payload), testDBPassword) {
		t.Fatalf("view leaked secret: %s", payload)
	}

	creds, err := env.service.Credentials(ctx, view.ID)
	if err != nil {
		t.Fatalf("Credentials: %v", err)
	}
	if creds.OwnerPAT != testPAT || creds.DBPassword != testDBPassword {
		t.Fatalf("decrypted credentials mismatch: %+v", creds)
	}
}

func TestCRUDAndSecretPreservation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	created, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := env.service.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "atelier-demo" || got.Version != "v0.16.0" {
		t.Fatalf("unexpected instance: %+v", got)
	}

	// Partial update without secrets must preserve them.
	newName := "atelier-demo-renamed"
	newVersion := "v0.17.0"
	updated, err := env.service.Update(ctx, created.ID, UpdateInput{Name: &newName, Version: &newVersion})
	if err != nil {
		t.Fatalf("Update metadata: %v", err)
	}
	if updated.Name != newName || updated.Version != newVersion {
		t.Fatalf("update not applied: %+v", updated)
	}
	if !updated.HasOwnerPAT || !updated.HasDBPassword {
		t.Fatalf("secrets lost on metadata update: %+v", updated)
	}
	creds, err := env.service.Credentials(ctx, created.ID)
	if err != nil {
		t.Fatalf("Credentials after metadata update: %v", err)
	}
	if creds.OwnerPAT != testPAT || creds.DBPassword != testDBPassword {
		t.Fatalf("secrets changed unexpectedly: %+v", creds)
	}

	// Empty secret values also preserve stored secrets (frontend blank field).
	empty := ""
	updated, err = env.service.Update(ctx, created.ID, UpdateInput{OwnerPAT: &empty, DBPassword: &empty})
	if err != nil {
		t.Fatalf("Update empty secrets: %v", err)
	}
	creds, err = env.service.Credentials(ctx, created.ID)
	if err != nil {
		t.Fatalf("Credentials after empty update: %v", err)
	}
	if creds.OwnerPAT != testPAT || creds.DBPassword != testDBPassword {
		t.Fatalf("empty update changed secrets: %+v", creds)
	}

	// Non-empty secrets rotate them.
	rotatedPAT := "mca_pat_rotated"
	rotatedPassword := "rotated-db-password"
	if _, err := env.service.Update(ctx, created.ID, UpdateInput{OwnerPAT: &rotatedPAT, DBPassword: &rotatedPassword}); err != nil {
		t.Fatalf("Update rotated secrets: %v", err)
	}
	creds, err = env.service.Credentials(ctx, created.ID)
	if err != nil {
		t.Fatalf("Credentials after rotation: %v", err)
	}
	if creds.OwnerPAT != rotatedPAT || creds.DBPassword != rotatedPassword {
		t.Fatalf("secrets not rotated: %+v", creds)
	}

	// Second instance + list ordering.
	secondInput := validCreateInput()
	secondInput.Name = "second-instance"
	secondInput.APIURL = "https://multica.example.com"
	secondInput.OwnerPAT = "mca_pat_second"
	secondInput.DBPassword = ""
	second, err := env.service.Create(ctx, secondInput)
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	if second.HasDBPassword {
		t.Fatal("passwordless instance should report has_db_password=false")
	}
	if creds, err := env.service.Credentials(ctx, second.ID); err != nil || creds.DBPassword != "" || creds.OwnerPAT != "mca_pat_second" {
		t.Fatalf("credentials for second: %+v, err=%v", creds, err)
	}

	list, err := env.service.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("List length = %d, want 2", len(list))
	}
	if list[0].ID != created.ID || list[1].ID != second.ID {
		t.Fatalf("unexpected list order: %+v", list)
	}

	if err := env.service.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := env.service.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete error = %v, want ErrNotFound", err)
	}
	if err := env.service.Delete(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete error = %v, want ErrNotFound", err)
	}
}

func TestCreateValidation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	_, err := env.service.Create(ctx, CreateInput{})
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	for _, field := range []string{"name", "api_url", "owner_pat", "db_host", "db_name", "db_user"} {
		if _, ok := validationErr.Fields[field]; !ok {
			t.Errorf("expected validation error for %s, got %v", field, validationErr.Fields)
		}
	}

	cases := []struct {
		name   string
		mutate func(*CreateInput)
		field  string
	}{
		{"bad url", func(in *CreateInput) { in.APIURL = "ftp://example.com" }, "api_url"},
		{"missing scheme", func(in *CreateInput) { in.APIURL = "example.com" }, "api_url"},
		{"credentials in url", func(in *CreateInput) { in.APIURL = "http://user:pass@example.com" }, "api_url"},
		{"bad port", func(in *CreateInput) { in.DBPort = 70000 }, "db_port"},
		{"negative port", func(in *CreateInput) { in.DBPort = -1 }, "db_port"},
		{"bad sslmode", func(in *CreateInput) { in.DBSSLMode = "something" }, "db_sslmode"},
		{"long name", func(in *CreateInput) { in.Name = strings.Repeat("x", 101) }, "name"},
		{"long version", func(in *CreateInput) { in.Version = strings.Repeat("v", 65) }, "version"},
		{"long pat", func(in *CreateInput) { in.OwnerPAT = strings.Repeat("p", 8193) }, "owner_pat"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := validCreateInput()
			tc.mutate(&input)
			_, err := env.service.Create(ctx, input)
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			if _, ok := validationErr.Fields[tc.field]; !ok {
				t.Fatalf("expected error for %s, got %v", tc.field, validationErr.Fields)
			}
		})
	}
}

func TestCreateDefaults(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	input := validCreateInput()
	input.DBPort = 0
	input.DBSSLMode = ""
	input.Version = ""
	view, err := env.service.Create(ctx, input)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if view.DBPort != 5432 || view.DBSSLMode != "prefer" || view.Version != "" {
		t.Fatalf("unexpected defaults: %+v", view)
	}
}

func TestCreateRejectsNonPublicAPIURL(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	blocked := []string{
		"http://127.0.0.1:8080",
		"http://10.0.0.5:8080",
		"http://172.16.5.4:8080",
		"http://192.168.1.10:8080",
		"http://169.254.169.254/latest/meta-data",
		"http://0.0.0.0:8080",
		"http://224.0.0.1:8080",
		"http://240.0.0.1:8080",
		"http://[::1]:8080",
		"http://[fe80::1]:8080",
		"http://internal.test:8080",
		"http://metadata.test:8080",
	}
	for _, apiURL := range blocked {
		t.Run(apiURL, func(t *testing.T) {
			input := validCreateInput()
			input.Name = "blocked-" + strings.ReplaceAll(strings.ReplaceAll(apiURL, ":", "-"), "/", "-")
			input.APIURL = apiURL
			_, err := env.service.Create(ctx, input)
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("Create(%q) error = %v, want ValidationError", apiURL, err)
			}
			reason, ok := validationErr.Fields["api_url"]
			if !ok {
				t.Fatalf("Create(%q) fields = %v, want api_url error", apiURL, validationErr.Fields)
			}
			if strings.Contains(reason, "127.0.0.1") || strings.Contains(reason, "10.0.0.8") ||
				strings.Contains(reason, "169.254.169.254") {
				t.Fatalf("validation error leaked resolved address: %q", reason)
			}
		})
	}
}

func TestCreateAllowsTailscaleCGNATAndPublicHost(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	for i, apiURL := range []string{
		"http://100.79.24.69:8080",
		"http://100.64.0.1:8080",
		"http://100.127.255.254:8080",
		"https://public.example.com",
		"https://93.184.216.34",
	} {
		input := validCreateInput()
		input.Name = "allowed-" + strings.Repeat("x", i)
		input.APIURL = apiURL
		if _, err := env.service.Create(ctx, input); err != nil {
			t.Fatalf("Create(%q) error = %v, want nil", apiURL, err)
		}
	}
}

func TestUpdateRejectsNonPublicAPIURL(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	badURL := "http://169.254.169.254:8080"
	_, err = env.service.Update(ctx, created.ID, UpdateInput{APIURL: &badURL})
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("Update error = %v, want ValidationError", err)
	}
	if _, ok := validationErr.Fields["api_url"]; !ok {
		t.Fatalf("fields = %v, want api_url", validationErr.Fields)
	}
	view, err := env.service.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if view.APIURL != "http://100.79.24.69:8080" {
		t.Fatalf("APIURL changed to %q after rejected update", view.APIURL)
	}
}

func TestNameConflict(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	first, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	if _, err := env.service.Create(ctx, validCreateInput()); !errors.Is(err, ErrNameConflict) {
		t.Fatalf("duplicate Create error = %v, want ErrNameConflict", err)
	}

	secondInput := validCreateInput()
	secondInput.Name = "second"
	second, err := env.service.Create(ctx, secondInput)
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	conflictingName := first.Name
	if _, err := env.service.Update(ctx, second.ID, UpdateInput{Name: &conflictingName}); !errors.Is(err, ErrNameConflict) {
		t.Fatalf("conflicting Update error = %v, want ErrNameConflict", err)
	}

	// Updating an instance without changing its name must succeed.
	sameName := second.Name
	if _, err := env.service.Update(ctx, second.ID, UpdateInput{Name: &sameName}); err != nil {
		t.Fatalf("same-name Update: %v", err)
	}
}

func TestUpdateValidation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	badName := "   "
	badURL := "not-a-url"
	badPort := 0
	deletedPort := 99999
	badSSL := "nope"
	_, err = env.service.Update(ctx, created.ID, UpdateInput{Name: &badName, APIURL: &badURL, DBPort: &badPort, DBSSLMode: &badSSL})
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	for _, field := range []string{"name", "api_url", "db_sslmode"} {
		if _, ok := validationErr.Fields[field]; !ok {
			t.Errorf("expected error for %s, got %v", field, validationErr.Fields)
		}
	}
	// DBPort 0 means "use default" in our normalizer; verify invalid high port rejected.
	_, err = env.service.Update(ctx, created.ID, UpdateInput{DBPort: &deletedPort})
	if !errors.As(err, &validationErr) {
		t.Fatalf("high port error = %v, want ValidationError", err)
	}
	if _, ok := validationErr.Fields["db_port"]; !ok {
		t.Fatalf("expected db_port error, got %v", validationErr.Fields)
	}
}

func TestUpdateVersionAndNotFound(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	updated, err := env.service.UpdateVersion(ctx, created.ID, "v0.16.1")
	if err != nil {
		t.Fatalf("UpdateVersion: %v", err)
	}
	if updated.Version != "v0.16.1" {
		t.Fatalf("Version = %q, want v0.16.1", updated.Version)
	}

	missing := "00000000-0000-4000-8000-000000000000"
	if _, err := env.service.Get(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing error = %v, want ErrNotFound", err)
	}
	name := "x"
	if _, err := env.service.Update(ctx, missing, UpdateInput{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update missing error = %v, want ErrNotFound", err)
	}
	if _, err := env.service.UpdateVersion(ctx, missing, "v1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateVersion missing error = %v, want ErrNotFound", err)
	}
	if _, err := env.service.Credentials(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Credentials missing error = %v, want ErrNotFound", err)
	}
}

func TestCiphertextCannotBeSwappedBetweenInstances(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	first, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	secondInput := validCreateInput()
	secondInput.Name = "second"
	second, err := env.service.Create(ctx, secondInput)
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}

	firstRaw, err := env.store.Get(ctx, first.ID)
	if err != nil {
		t.Fatalf("store.Get first: %v", err)
	}
	secondRaw, err := env.store.Get(ctx, second.ID)
	if err != nil {
		t.Fatalf("store.Get second: %v", err)
	}
	secondRaw.OwnerPATCiphertext = firstRaw.OwnerPATCiphertext
	if err := env.store.Update(ctx, secondRaw); err != nil {
		t.Fatalf("store.Update swapped ciphertext: %v", err)
	}
	if _, err := env.service.Credentials(ctx, second.ID); err == nil {
		t.Fatal("expected swapped ciphertext to fail AAD verification")
	}
}

func TestCreatedTimestamps(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.service.Create(ctx, validCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not set: %+v", created)
	}
	before := created.UpdatedAt
	name := "renamed"
	updated, err := env.service.Update(ctx, created.ID, UpdateInput{Name: &name})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.CreatedAt != created.CreatedAt {
		t.Fatalf("created_at changed on update")
	}
	if updated.UpdatedAt.Before(before) {
		t.Fatalf("updated_at went backwards: %v -> %v", before, updated.UpdatedAt)
	}
}
