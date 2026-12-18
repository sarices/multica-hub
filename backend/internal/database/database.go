package database

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaFS embed.FS

const pragmas = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

// Open opens the Hub's SQLite database, creating parent directories as needed.
// The SQLite driver is pure Go (modernc.org/sqlite), so the server builds without CGO.
func Open(path string) (*sql.DB, error) {
	dsn := path
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, fmt.Errorf("create database directory: %w", err)
			}
		}
		// Create the database file as owner-only before SQLite opens it, and
		// tighten permissions of an existing file left at a looser mode.
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, fmt.Errorf("prepare sqlite database file: %w", err)
		}
		if err := file.Close(); err != nil {
			return nil, fmt.Errorf("close prepared sqlite database file: %w", err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, fmt.Errorf("tighten sqlite database permissions: %w", err)
		}
		dsn = "file:" + filepath.ToSlash(path) + "?" + pragmas
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	// SQLite allows a single writer; a single pooled connection avoids
	// "database is locked" errors and keeps :memory: databases consistent.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}
	if path != ":memory:" {
		if err := TightenPermissions(path); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

// TightenPermissions restricts the SQLite database file and its -wal/-shm
// sidecar files to owner read/write only (0600). Missing sidecar files are
// ignored. Call it after operations that may create fresh sidecar files (for
// example after the first migration write).
func TightenPermissions(path string) error {
	if path == "" || path == ":memory:" {
		return nil
	}
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(candidate, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("chmod %s: %w", candidate, err)
		}
	}
	return nil
}

// Migrate applies the embedded schema. Every statement is idempotent.
func Migrate(db *sql.DB) error {
	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		return fmt.Errorf("read schema: %w", err)
	}
	if _, err := db.Exec(string(schema)); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	// The first migration write creates the -wal/-shm sidecar files; tighten
	// them to 0600 as part of startup.
	if path, err := databaseFilePath(db); err == nil && path != "" {
		if err := TightenPermissions(path); err != nil {
			return err
		}
	}
	return nil
}

func databaseFilePath(db *sql.DB) (string, error) {
	rows, err := db.Query("PRAGMA database_list")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", err
		}
		if name == "main" {
			return file, nil
		}
	}
	return "", rows.Err()
}
