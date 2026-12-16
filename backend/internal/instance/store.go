package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrNotFound indicates no instance exists for the requested id.
	ErrNotFound = errors.New("instance not found")
	// ErrNameConflict indicates the instance name is already registered.
	ErrNameConflict = errors.New("instance name already exists")
)

const instanceColumns = `id, name, api_url, owner_pat_ciphertext, db_host, db_port, db_name, db_user, db_password_ciphertext, db_sslmode, version, created_at, updated_at`

// Store persists instances in the Hub's SQLite database.
type Store struct {
	db *sql.DB
}

// NewStore creates a Store backed by the given database handle.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func scanInstance(scanner interface{ Scan(dest ...any) error }) (*Instance, error) {
	var inst Instance
	var createdAt, updatedAt string
	err := scanner.Scan(
		&inst.ID,
		&inst.Name,
		&inst.APIURL,
		&inst.OwnerPATCiphertext,
		&inst.DBHost,
		&inst.DBPort,
		&inst.DBName,
		&inst.DBUser,
		&inst.DBPasswordCiphertext,
		&inst.DBSSLMode,
		&inst.Version,
		&createdAt,
		&updatedAt,
	)
	if err != nil {
		return nil, err
	}
	inst.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	inst.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	return &inst, nil
}

func mapWriteError(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed") {
		return ErrNameConflict
	}
	return err
}

// List returns all registered instances ordered by creation time.
func (s *Store) List(ctx context.Context) ([]Instance, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+instanceColumns+" FROM instances ORDER BY created_at ASC, name ASC")
	if err != nil {
		return nil, fmt.Errorf("list instances: %w", err)
	}
	defer rows.Close()

	instances := make([]Instance, 0)
	for rows.Next() {
		inst, err := scanInstance(rows)
		if err != nil {
			return nil, fmt.Errorf("scan instance: %w", err)
		}
		instances = append(instances, *inst)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate instances: %w", err)
	}
	return instances, nil
}

// Get fetches a single instance by id.
func (s *Store) Get(ctx context.Context, id string) (*Instance, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+instanceColumns+" FROM instances WHERE id = ?", id)
	inst, err := scanInstance(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get instance: %w", err)
	}
	return inst, nil
}

// Create inserts a new instance.
func (s *Store) Create(ctx context.Context, inst *Instance) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO instances (`+instanceColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inst.ID,
		inst.Name,
		inst.APIURL,
		inst.OwnerPATCiphertext,
		inst.DBHost,
		inst.DBPort,
		inst.DBName,
		inst.DBUser,
		inst.DBPasswordCiphertext,
		inst.DBSSLMode,
		inst.Version,
		formatTime(inst.CreatedAt),
		formatTime(inst.UpdatedAt),
	)
	if err := mapWriteError(err); err != nil {
		return fmt.Errorf("create instance: %w", err)
	}
	return nil
}

// Update replaces all mutable fields of an existing instance.
func (s *Store) Update(ctx context.Context, inst *Instance) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE instances SET name = ?, api_url = ?, owner_pat_ciphertext = ?, db_host = ?, db_port = ?, db_name = ?, db_user = ?, db_password_ciphertext = ?, db_sslmode = ?, version = ?, updated_at = ? WHERE id = ?`,
		inst.Name,
		inst.APIURL,
		inst.OwnerPATCiphertext,
		inst.DBHost,
		inst.DBPort,
		inst.DBName,
		inst.DBUser,
		inst.DBPasswordCiphertext,
		inst.DBSSLMode,
		inst.Version,
		formatTime(inst.UpdatedAt),
		inst.ID,
	)
	if err := mapWriteError(err); err != nil {
		return fmt.Errorf("update instance: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update instance rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes an instance by id.
func (s *Store) Delete(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM instances WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete instance: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete instance rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
