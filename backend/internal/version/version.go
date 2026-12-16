// Package version detects the Multica release behind an instance database by
// reading its schema_migrations table and rejects releases this Hub cannot
// manage.
package version

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Result is the outcome of inspecting an instance database's schema_migrations
// table.
type Result struct {
	Version         string
	Known           bool
	Supported       bool
	Migrations      int
	LatestMigration string
	Digest          string
}

// UnsupportedError is returned by Check when the instance's schema_migrations
// does not match a supported Multica release.
type UnsupportedError struct {
	Result    Result
	Supported []string
}

func (e *UnsupportedError) Error() string {
	supported := strings.Join(e.Supported, ", ")
	if supported == "" {
		supported = "none"
	}
	if e.Result.Known {
		return fmt.Sprintf(
			"unsupported Multica version %s: this hub supports %s; upgrade the instance or add support for %s",
			e.Result.Version, supported, e.Result.Version,
		)
	}
	if e.Result.Migrations == 0 {
		return fmt.Sprintf(
			"unknown Multica version: schema_migrations is empty; supported versions: %s",
			supported,
		)
	}
	return fmt.Sprintf(
		"unknown Multica version: schema_migrations has %d applied migrations (latest %s) and matches no known release; supported versions: %s",
		e.Result.Migrations, e.Result.LatestMigration, supported,
	)
}

// SchemaTableError reports that the database has no schema_migrations table,
// which means it is not a Multica database (or the credentials cannot see it).
type SchemaTableError struct {
	Err error
}

func (e *SchemaTableError) Error() string {
	return "database is not a Multica instance: schema_migrations table not found"
}

func (e *SchemaTableError) Unwrap() error {
	return e.Err
}

// Querier is implemented by *sql.DB and *sql.Tx.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Identify matches the applied migration versions against the known release
// catalog. It never fails: an unrecognized set yields Result{Known: false}.
func Identify(versions []string) Result {
	return identifyWithCatalog(versions, catalog)
}

func identifyWithCatalog(versions []string, releases []release) Result {
	cleaned := make([]string, len(versions))
	for i, v := range versions {
		cleaned[i] = strings.TrimSpace(v)
	}
	sort.Strings(cleaned)
	digest := digestVersions(cleaned)
	res := Result{
		Migrations: len(cleaned),
		Digest:     digest,
	}
	if len(cleaned) > 0 {
		res.LatestMigration = cleaned[len(cleaned)-1]
	}
	for _, rel := range releases {
		if rel.migrations == res.Migrations && rel.digest == digest {
			res.Version = rel.version
			res.Known = true
			res.Supported = rel.supported
			break
		}
	}
	return res
}

// CheckVersions is the pure version gate. It accepts only known, supported
// releases and returns *UnsupportedError otherwise.
func CheckVersions(versions []string) (Result, error) {
	return checkVersionsWithCatalog(versions, catalog)
}

func checkVersionsWithCatalog(versions []string, releases []release) (Result, error) {
	res := identifyWithCatalog(versions, releases)
	if res.Known && res.Supported {
		return res, nil
	}
	supported := make([]string, 0, len(releases))
	for _, rel := range releases {
		if rel.supported {
			supported = append(supported, rel.version)
		}
	}
	return res, &UnsupportedError{Result: res, Supported: supported}
}

// Detect reads schema_migrations and reports the identified release without
// rejecting unknown or unsupported versions. Infrastructure failures (missing
// table, connection loss) are returned as errors.
func Detect(ctx context.Context, q Querier) (Result, error) {
	versions, err := QueryVersions(ctx, q)
	if err != nil {
		return Result{}, err
	}
	return Identify(versions), nil
}

// Check reads schema_migrations and rejects any schema that does not match a
// supported Multica release.
func Check(ctx context.Context, q Querier) (Result, error) {
	versions, err := QueryVersions(ctx, q)
	if err != nil {
		return Result{}, err
	}
	return CheckVersions(versions)
}

// QueryVersions returns the applied migration names from schema_migrations.
func QueryVersions(ctx context.Context, q Querier) ([]string, error) {
	if q == nil {
		return nil, errors.New("version: nil database handle")
	}
	rows, err := q.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		if isMissingTable(err) {
			return nil, &SchemaTableError{Err: err}
		}
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	defer rows.Close()

	var versions []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scan schema_migrations.version: %w", err)
		}
		versions = append(versions, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema_migrations: %w", err)
	}
	return versions, nil
}

func digestVersions(sorted []string) string {
	h := sha256.New()
	for _, v := range sorted {
		h.Write([]byte(v))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func isMissingTable(err error) bool {
	var sqlStater interface{ SQLState() string }
	if errors.As(err, &sqlStater) && sqlStater.SQLState() == "42P01" {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "schema_migrations") &&
		(strings.Contains(msg, "does not exist") || strings.Contains(msg, "no such table") || strings.Contains(msg, "undefined table"))
}
