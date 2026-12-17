package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const lockoutTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

const (
	defaultMaxFailures    = 5
	defaultLockDuration   = 15 * time.Minute
	defaultFailureWindow  = 15 * time.Minute
	staleLockoutRetention = 24 * time.Hour
)

// LockoutOptions configures per-IP login failure lockout.
type LockoutOptions struct {
	Store          LockoutStore
	MaxFailures    int
	LockDuration   time.Duration
	FailureWindow  time.Duration
	TrustedProxies []netip.Prefix
	Allowlist      []netip.Prefix
	Now            func() time.Time
}

// LockoutStatus reports whether a client IP is currently locked.
type LockoutStatus struct {
	Locked      bool
	LockedUntil time.Time
	FailedCount int
}

// Remaining returns how long is left until the lock expires relative to now.
func (s LockoutStatus) Remaining(now time.Time) time.Duration {
	if !s.Locked || !s.LockedUntil.After(now) {
		return 0
	}
	return s.LockedUntil.Sub(now)
}

// LockoutStore persists consecutive login failures and lock deadlines. Keys
// are derived from the client IP so a locked source never blocks other
// operators.
type LockoutStore interface {
	Status(ctx context.Context, ipKey string, now time.Time) (LockoutStatus, error)
	RecordFailure(ctx context.Context, ipKey string, now time.Time, maxFailures int, lockDuration, failureWindow time.Duration) (LockoutStatus, error)
	Clear(ctx context.Context, ipKey string) error
}

// SQLiteLockoutStore stores login lockout state in the Hub's SQLite database.
// The login_lockouts table is created by database.Migrate.
type SQLiteLockoutStore struct {
	db *sql.DB
}

// NewSQLiteLockoutStore creates a lockout store backed by db.
func NewSQLiteLockoutStore(db *sql.DB) (*SQLiteLockoutStore, error) {
	if db == nil {
		return nil, errors.New("auth: nil database handle")
	}
	return &SQLiteLockoutStore{db: db}, nil
}

// Status reads the current lockout state for ipKey without modifying it.
func (s *SQLiteLockoutStore) Status(ctx context.Context, ipKey string, now time.Time) (LockoutStatus, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()

	var count int
	var lastFailedRaw, lockedUntilRaw string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT failed_count, last_failed_at, locked_until FROM login_lockouts WHERE ip_key = ?`,
		ipKey,
	).Scan(&count, &lastFailedRaw, &lockedUntilRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return LockoutStatus{}, nil
	}
	if err != nil {
		return LockoutStatus{}, fmt.Errorf("auth: read login lockout: %w", err)
	}
	lockedUntil, _ := parseLockoutTime(lockedUntilRaw)
	if !lockedUntil.IsZero() && now.Before(lockedUntil) {
		return LockoutStatus{Locked: true, LockedUntil: lockedUntil, FailedCount: count}, nil
	}
	if !lockedUntil.IsZero() {
		// An expired lock resets the consecutive failure counter.
		return LockoutStatus{}, nil
	}
	return LockoutStatus{FailedCount: count}, nil
}

// RecordFailure increments the consecutive failure counter for ipKey and
// locks the key for lockDuration once maxFailures is reached. Failures older
// than failureWindow (or an expired lock) restart the count at zero.
func (s *SQLiteLockoutStore) RecordFailure(
	ctx context.Context,
	ipKey string,
	now time.Time,
	maxFailures int,
	lockDuration time.Duration,
	failureWindow time.Duration,
) (LockoutStatus, error) {
	if maxFailures <= 0 {
		maxFailures = defaultMaxFailures
	}
	if lockDuration <= 0 {
		lockDuration = defaultLockDuration
	}
	if failureWindow <= 0 {
		failureWindow = lockDuration
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return LockoutStatus{}, fmt.Errorf("auth: begin login lockout tx: %w", err)
	}
	defer tx.Rollback()

	count := 0
	var lastFailedRaw, lockedUntilRaw string
	err = tx.QueryRowContext(
		ctx,
		`SELECT failed_count, last_failed_at, locked_until FROM login_lockouts WHERE ip_key = ?`,
		ipKey,
	).Scan(&count, &lastFailedRaw, &lockedUntilRaw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return LockoutStatus{}, fmt.Errorf("auth: read login lockout: %w", err)
	}

	lockedUntil, _ := parseLockoutTime(lockedUntilRaw)
	if !lockedUntil.IsZero() && now.Before(lockedUntil) {
		return LockoutStatus{Locked: true, LockedUntil: lockedUntil, FailedCount: count}, nil
	}
	if !lockedUntil.IsZero() {
		count = 0
	}
	lastFailed, _ := parseLockoutTime(lastFailedRaw)
	if lastFailed.IsZero() || now.Sub(lastFailed) > failureWindow {
		count = 0
	}
	count++

	var newLockedUntil time.Time
	if count >= maxFailures {
		newLockedUntil = now.Add(lockDuration)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO login_lockouts (ip_key, failed_count, last_failed_at, locked_until)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(ip_key) DO UPDATE SET
		     failed_count = excluded.failed_count,
		     last_failed_at = excluded.last_failed_at,
		     locked_until = excluded.locked_until`,
		ipKey,
		count,
		formatLockoutTime(now),
		formatLockoutTime(newLockedUntil),
	); err != nil {
		return LockoutStatus{}, fmt.Errorf("auth: write login lockout: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM login_lockouts WHERE locked_until = '' AND last_failed_at < ?`,
		formatLockoutTime(now.Add(-staleLockoutRetention)),
	); err != nil {
		return LockoutStatus{}, fmt.Errorf("auth: prune stale login lockouts: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return LockoutStatus{}, fmt.Errorf("auth: commit login lockout: %w", err)
	}
	return LockoutStatus{
		Locked:      !newLockedUntil.IsZero(),
		LockedUntil: newLockedUntil,
		FailedCount: count,
	}, nil
}

// Clear removes the failure state for ipKey after a successful login.
func (s *SQLiteLockoutStore) Clear(ctx context.Context, ipKey string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_lockouts WHERE ip_key = ?`, ipKey); err != nil {
		return fmt.Errorf("auth: clear login lockout: %w", err)
	}
	return nil
}

func formatLockoutTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(lockoutTimeLayout)
}

func parseLockoutTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(lockoutTimeLayout, raw)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

// resolveClientAddr returns the client IP used for lockout accounting. The
// connection peer is authoritative unless it is a configured trusted proxy;
// in that case X-Forwarded-For is walked right-to-left so spoofed leftmost
// entries cannot masquerade as a new client IP.
func resolveClientAddr(r *http.Request, trusted []netip.Prefix) netip.Addr {
	peer := parseRemoteAddr(r.RemoteAddr)
	if !peer.IsValid() {
		return netip.Addr{}
	}
	if len(trusted) == 0 || !addrInPrefixes(peer, trusted) {
		return peer
	}
	hosts := make([]netip.Addr, 0, 4)
	for _, header := range r.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(header, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			addr, err := netip.ParseAddr(part)
			if err != nil {
				continue
			}
			hosts = append(hosts, addr.Unmap())
		}
	}
	for i := len(hosts) - 1; i >= 0; i-- {
		if !addrInPrefixes(hosts[i], trusted) {
			return hosts[i]
		}
	}
	return peer
}

func parseRemoteAddr(raw string) netip.Addr {
	raw = strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}
	}
	if addr.Zone() != "" {
		addr = addr.WithZone("")
	}
	return addr.Unmap()
}

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// lockoutKey normalizes an address into the lockout bucket key. IPv4 uses the
// exact address; IPv6 uses the /64 allocation so rotating privacy addresses
// inside one allocation does not bypass the lock.
func lockoutKey(addr netip.Addr) string {
	if !addr.IsValid() {
		return "invalid"
	}
	addr = addr.Unmap()
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().String()
	}
	return addr.String()
}

func formatRemaining(d time.Duration) string {
	seconds := int64(math.Ceil(d.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	minutes := seconds / 60
	rest := seconds % 60
	if rest == 0 {
		return fmt.Sprintf("%d 分钟", minutes)
	}
	return fmt.Sprintf("%d 分 %d 秒", minutes, rest)
}
