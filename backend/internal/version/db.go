package version

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	DefaultDBPort    = 5432
	DefaultDBSSLMode = "prefer"
)

// DBConfig is the PostgreSQL connection information for a Multica instance
// database.
type DBConfig struct {
	Host     string
	Port     int
	Database string
	User     string
	Password string
	SSLMode  string
}

func (c DBConfig) withDefaults() DBConfig {
	if c.Port == 0 {
		c.Port = DefaultDBPort
	}
	if c.SSLMode == "" {
		c.SSLMode = DefaultDBSSLMode
	}
	return c
}

func (c DBConfig) validate() error {
	if strings.TrimSpace(c.Host) == "" {
		return errors.New("version: database host is required")
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("version: invalid database port %d", c.Port)
	}
	if strings.TrimSpace(c.Database) == "" {
		return errors.New("version: database name is required")
	}
	if strings.TrimSpace(c.User) == "" {
		return errors.New("version: database user is required")
	}
	return nil
}

// DSN renders the config as a postgres:// URL.
func (c DBConfig) DSN() string {
	c = c.withDefaults()
	u := &url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		Path:   "/" + c.Database,
	}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	} else if c.User != "" {
		u.User = url.User(c.User)
	}
	q := url.Values{}
	q.Set("sslmode", c.SSLMode)
	q.Set("connect_timeout", "5")
	u.RawQuery = q.Encode()
	return u.String()
}

// Redacted returns a description of the config safe to log: the password is
// never included.
func (c DBConfig) Redacted() string {
	c = c.withDefaults()
	return fmt.Sprintf("%s@%s:%d/%s", c.User, c.Host, c.Port, c.Database)
}

// OpenDB opens and pings a PostgreSQL connection pool for a Multica instance.
// The caller must close the returned *sql.DB.
func OpenDB(ctx context.Context, cfg DBConfig) (*sql.DB, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return OpenURL(ctx, cfg.DSN())
}

// OpenURL opens and pings a PostgreSQL connection pool from a DSN or
// postgres:// URL. The caller must close the returned *sql.DB.
func OpenURL(ctx context.Context, dsn string) (*sql.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("version: database URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres database: %w", err)
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to postgres database: %w", err)
	}
	return db, nil
}

// CheckDB opens the instance database, runs the version gate, and closes the
// connection.
func CheckDB(ctx context.Context, cfg DBConfig) (Result, error) {
	db, err := OpenDB(ctx, cfg)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	return Check(ctx, db)
}

// CheckURL opens the instance database from a DSN, runs the version gate, and
// closes the connection.
func CheckURL(ctx context.Context, dsn string) (Result, error) {
	db, err := OpenURL(ctx, dsn)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	return Check(ctx, db)
}
