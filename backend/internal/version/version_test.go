package version

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCatalogSupportsMulticaV0160(t *testing.T) {
	supported := SupportedVersions()
	if len(supported) != 1 || supported[0] != "v0.16.0" {
		t.Fatalf("SupportedVersions() = %v, want [v0.16.0]", supported)
	}

	var found *release
	for i := range catalog {
		if catalog[i].version == "v0.16.0" {
			found = &catalog[i]
			break
		}
	}
	if found == nil {
		t.Fatal("catalog is missing v0.16.0")
	}
	if !found.supported {
		t.Fatal("v0.16.0 must be supported")
	}
	if found.migrations != 855 {
		t.Fatalf("v0.16.0 migration count = %d, want 855", found.migrations)
	}
	if found.digest != "71cfa76d594eeb34e43a6212e8df077ab26181c821f86bcd407799a8eda667ac" {
		t.Fatalf("v0.16.0 digest changed: %s", found.digest)
	}
	if found.latest != "831_cli_login_code_consumed_idx" {
		t.Fatalf("v0.16.0 latest migration = %q", found.latest)
	}

	// A second recognized release must not be attachable.
	for _, rel := range catalog {
		if rel.version != "v0.16.0" && rel.supported {
			t.Fatalf("unexpected supported release %s", rel.version)
		}
	}
}

func TestSupportedVersionsReturnsCopy(t *testing.T) {
	supported := SupportedVersions()
	supported[0] = "mutated"
	if got := SupportedVersions(); got[0] != "v0.16.0" {
		t.Fatalf("SupportedVersions() was mutated: %v", got)
	}
}

func testCatalog(t *testing.T) []release {
	t.Helper()
	oldVersions := []string{"001_init", "002_agent_config"}
	newVersions := []string{"001_init", "002_agent_config", "003_task_context"}
	return []release{
		{
			version:    "v2.0.0",
			supported:  true,
			migrations: len(newVersions),
			digest:     testDigest(newVersions),
			latest:     "003_task_context",
		},
		{
			version:    "v1.0.0",
			supported:  false,
			migrations: len(oldVersions),
			digest:     testDigest(oldVersions),
			latest:     "002_agent_config",
		},
	}
}

func testDigest(versions []string) string {
	sorted := append([]string(nil), versions...)
	sort.Strings(sorted)
	h := sha256.New()
	for _, v := range sorted {
		h.Write([]byte(v))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestCheckVersionsAcceptsSupportedRelease(t *testing.T) {
	releases := testCatalog(t)
	// Migration rows can arrive in any order from the database.
	res, err := checkVersionsWithCatalog([]string{"003_task_context", "001_init", "002_agent_config"}, releases)
	if err != nil {
		t.Fatalf("checkVersionsWithCatalog() error = %v", err)
	}
	if !res.Known || !res.Supported || res.Version != "v2.0.0" {
		t.Fatalf("result = %+v, want known supported v2.0.0", res)
	}
	if res.Migrations != 3 || res.LatestMigration != "003_task_context" {
		t.Fatalf("result metadata = %+v", res)
	}
}

func TestCheckVersionsRejectsKnownButUnsupportedRelease(t *testing.T) {
	releases := testCatalog(t)
	res, err := checkVersionsWithCatalog([]string{"002_agent_config", "001_init"}, releases)
	if err == nil {
		t.Fatal("expected error for unsupported release")
	}
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error type = %T, want *UnsupportedError", err)
	}
	if !res.Known || res.Supported || res.Version != "v1.0.0" {
		t.Fatalf("result = %+v, want known unsupported v1.0.0", res)
	}
	msg := err.Error()
	for _, want := range []string{"unsupported Multica version v1.0.0", "supports v2.0.0"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q missing %q", msg, want)
		}
	}
}

func TestCheckVersionsRejectsUnknownSchema(t *testing.T) {
	releases := testCatalog(t)
	res, err := checkVersionsWithCatalog([]string{"001_init", "002_agent_config", "999_future"}, releases)
	if err == nil {
		t.Fatal("expected error for unknown schema")
	}
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error type = %T, want *UnsupportedError", err)
	}
	if res.Known || res.Supported || res.Version != "" {
		t.Fatalf("result = %+v, want unknown", res)
	}
	msg := err.Error()
	for _, want := range []string{"unknown Multica version", "3 applied migrations", "999_future", "supported versions: v2.0.0"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q missing %q", msg, want)
		}
	}
}

func TestCheckVersionsRejectsEmptySchema(t *testing.T) {
	releases := testCatalog(t)
	res, err := checkVersionsWithCatalog(nil, releases)
	if err == nil {
		t.Fatal("expected error for empty schema_migrations")
	}
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error type = %T, want *UnsupportedError", err)
	}
	if res.Known || res.Supported || res.Migrations != 0 {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(err.Error(), "schema_migrations is empty") {
		t.Fatalf("error = %q, want empty-schema hint", err)
	}
}

func TestIdentifyTrimsWhitespace(t *testing.T) {
	releases := testCatalog(t)
	res := identifyWithCatalog([]string{" 001_init ", "002_agent_config\n", "003_task_context"}, releases)
	if !res.Known || res.Version != "v2.0.0" {
		t.Fatalf("result = %+v, want v2.0.0", res)
	}
}

func TestQueryVersionsAndCheckWithDatabase(t *testing.T) {
	versions := []string{"003_task_context", "001_init", "002_agent_config"}
	db := openFakeDB(t, versions, nil)
	defer db.Close()

	got, err := QueryVersions(context.Background(), db)
	if err != nil {
		t.Fatalf("QueryVersions() error = %v", err)
	}
	if len(got) != len(versions) {
		t.Fatalf("QueryVersions() = %v", got)
	}

	oldCatalog := catalog
	catalog = testCatalog(t)
	defer func() { catalog = oldCatalog }()

	res, err := Check(context.Background(), db)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if res.Version != "v2.0.0" || !res.Supported {
		t.Fatalf("Check() = %+v", res)
	}

	res, err = Detect(context.Background(), db)
	if err != nil {
		t.Fatalf("Detect() error = %v", err)
	}
	if res.Version != "v2.0.0" {
		t.Fatalf("Detect() = %+v", res)
	}
}

func TestCheckMissingSchemaTable(t *testing.T) {
	db := openFakeDB(t, nil, &fakePGError{
		code:    "42P01",
		message: `ERROR: relation "schema_migrations" does not exist (SQLSTATE 42P01)`,
	})
	defer db.Close()

	_, err := Check(context.Background(), db)
	if err == nil {
		t.Fatal("expected error when schema_migrations is missing")
	}
	var tableErr *SchemaTableError
	if !errors.As(err, &tableErr) {
		t.Fatalf("error type = %T, want *SchemaTableError", err)
	}
	if !strings.Contains(err.Error(), "not a Multica instance") {
		t.Fatalf("error = %q", err)
	}
	if tableErr.Unwrap() == nil {
		t.Fatal("SchemaTableError should wrap the driver error")
	}
}

func TestQueryVersionsWrapsOtherErrors(t *testing.T) {
	db := openFakeDB(t, nil, errors.New("connection reset"))
	defer db.Close()

	_, err := Check(context.Background(), db)
	if err == nil {
		t.Fatal("expected error")
	}
	var tableErr *SchemaTableError
	if errors.As(err, &tableErr) {
		t.Fatalf("connection error misclassified as missing table: %v", err)
	}
	if !strings.Contains(err.Error(), "read schema_migrations") {
		t.Fatalf("error = %q", err)
	}
}

func TestQueryVersionsNilHandle(t *testing.T) {
	if _, err := QueryVersions(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil handle")
	}
}

func TestDBConfigDSN(t *testing.T) {
	cfg := DBConfig{
		Host:     "127.0.0.1",
		Database: "multica",
		User:     "multica",
		Password: "p@ss:/?#word",
	}
	dsn := cfg.DSN()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	if u.Scheme != "postgres" || u.Host != "127.0.0.1:5432" || u.Path != "/multica" {
		t.Fatalf("unexpected DSN %q", dsn)
	}
	password, _ := u.User.Password()
	if u.User.Username() != "multica" || password != "p@ss:/?#word" {
		t.Fatalf("credentials not escaped correctly: %q", dsn)
	}
	if got := u.Query().Get("sslmode"); got != "prefer" {
		t.Fatalf("sslmode = %q, want prefer", got)
	}
	if got := u.Query().Get("connect_timeout"); got != "5" {
		t.Fatalf("connect_timeout = %q, want 5", got)
	}
}

func TestDBConfigDSNIPv6AndRedaction(t *testing.T) {
	cfg := DBConfig{
		Host:     "2001:db8::1",
		Port:     6432,
		Database: "multica",
		User:     "reader",
		Password: "secret",
		SSLMode:  "require",
	}
	u, err := url.Parse(cfg.DSN())
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	if u.Host != "[2001:db8::1]:6432" {
		t.Fatalf("host = %q, want bracketed IPv6 with port", u.Host)
	}
	if got := u.Query().Get("sslmode"); got != "require" {
		t.Fatalf("sslmode = %q, want require", got)
	}
	if redacted := cfg.Redacted(); strings.Contains(redacted, "secret") {
		t.Fatalf("redacted config leaks password: %q", redacted)
	}
}

func TestOpenDBValidatesConfig(t *testing.T) {
	cases := []DBConfig{
		{Database: "multica", User: "multica"},
		{Host: "db", Database: "multica", User: "multica", Port: 70000},
		{Host: "db", User: "multica"},
		{Host: "db", Database: "multica"},
	}
	for i, cfg := range cases {
		if _, err := OpenDB(context.Background(), cfg); err == nil {
			t.Fatalf("case %d: expected validation error", i)
		}
	}
}

func TestCheckAllPreservesOrderAndReportsPerTargetErrors(t *testing.T) {
	outcomes := CheckAll(context.Background(), []Target{
		{InstanceID: "a", Name: "first", DB: DBConfig{Database: "multica", User: "multica"}},
		{InstanceID: "b", Name: "second", DB: DBConfig{Host: "db", Database: "multica", User: "multica", Port: 70000}},
	})
	if len(outcomes) != 2 {
		t.Fatalf("len(outcomes) = %d, want 2", len(outcomes))
	}
	for i, outcome := range outcomes {
		if outcome.Err == nil {
			t.Fatalf("outcome %d: expected error for invalid config", i)
		}
	}
	if outcomes[0].Target.InstanceID != "a" || outcomes[1].Target.InstanceID != "b" {
		t.Fatalf("order not preserved: %+v", outcomes)
	}
}

type fakePGError struct {
	code    string
	message string
}

func (e *fakePGError) Error() string    { return e.message }
func (e *fakePGError) SQLState() string { return e.code }

var fakeDriverSeq atomic.Int64

func openFakeDB(t *testing.T, versions []string, queryErr error) *sql.DB {
	t.Helper()
	name := fmt.Sprintf("version-fake-%d", fakeDriverSeq.Add(1))
	sql.Register(name, &fakeDriver{versions: versions, queryErr: queryErr})
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	return db
}

type fakeDriver struct {
	versions []string
	queryErr error
}

func (d *fakeDriver) Open(string) (driver.Conn, error) {
	return &fakeConn{driver: d}, nil
}

type fakeConn struct {
	driver *fakeDriver
}

func (c *fakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions not supported")
}

func (c *fakeConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	if c.driver.queryErr != nil {
		return nil, c.driver.queryErr
	}
	return &fakeRows{versions: c.driver.versions}, nil
}

type fakeRows struct {
	versions []string
	index    int
}

func (r *fakeRows) Columns() []string { return []string{"version"} }
func (r *fakeRows) Close() error      { return nil }

func (r *fakeRows) Next(dest []driver.Value) error {
	if r.index >= len(r.versions) {
		return io.EOF
	}
	dest[0] = r.versions[r.index]
	r.index++
	return nil
}
