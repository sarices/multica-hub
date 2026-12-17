package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sarices/multica-hub/backend/internal/version"
)

// AccountStore reads users and performs the soft-delete transaction against a
// Multica instance's PostgreSQL database.
type AccountStore interface {
	ListAccounts(ctx context.Context, cfg version.DBConfig, query AccountQuery) ([]Account, error)
	SoftDeleteAccount(ctx context.Context, cfg version.DBConfig, userID, confirmEmail string, now time.Time) (Account, error)
}

// PGStore is the PostgreSQL implementation of AccountStore.
type PGStore struct {
	open func(ctx context.Context, cfg version.DBConfig) (*sql.DB, error)
}

// NewPGStore creates a PostgreSQL-backed account store.
func NewPGStore() *PGStore {
	return &PGStore{open: version.OpenDB}
}

// ListAccounts returns every matching user row for one instance with its
// workspace memberships. Soft-deleted users are included with status deleted.
func (s *PGStore) ListAccounts(ctx context.Context, cfg version.DBConfig, query AccountQuery) ([]Account, error) {
	db, err := s.open(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("accounts: open instance database: %w", err)
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
		SELECT u.id::text, u.name, u.email, COALESCE(u.avatar_url, ''),
		       u.created_at, u.updated_at, u.deleted_at,
		       m.id::text, m.workspace_id::text, COALESCE(w.name, ''), m.role, m.created_at
		FROM "user" u
		LEFT JOIN member m ON m.user_id = u.id
		LEFT JOIN workspace w ON w.id = m.workspace_id
		WHERE (
			$1::text = '' OR
			strpos(lower(u.name), lower($1::text)) > 0 OR
			strpos(lower(u.email), lower($1::text)) > 0 OR
			strpos(lower(u.id::text), lower($1::text)) > 0 OR
			EXISTS (
				SELECT 1 FROM member m2 JOIN workspace w2 ON w2.id = m2.workspace_id
				WHERE m2.user_id = u.id AND strpos(lower(w2.name), lower($1::text)) > 0
			)
		)
		AND (
			$2::text = '' OR
			($2::text = 'deleted' AND u.deleted_at IS NOT NULL) OR
			($2::text = 'active' AND u.deleted_at IS NULL)
		)
		ORDER BY u.created_at DESC, u.id ASC, m.created_at ASC, m.id ASC`,
		strings.TrimSpace(query.Search), strings.TrimSpace(query.Status),
	)
	if err != nil {
		return nil, fmt.Errorf("accounts: query users: %w", err)
	}
	defer rows.Close()

	out := make([]Account, 0)
	index := make(map[string]int)
	for rows.Next() {
		var (
			accountID, name, email, avatarURL string
			createdAt, updatedAt              time.Time
			deletedAt                         sql.NullTime
			memberID, workspaceID             sql.NullString
			workspaceName, role               sql.NullString
			memberCreatedAt                   sql.NullTime
		)
		if err := rows.Scan(
			&accountID, &name, &email, &avatarURL,
			&createdAt, &updatedAt, &deletedAt,
			&memberID, &workspaceID, &workspaceName, &role, &memberCreatedAt,
		); err != nil {
			return nil, fmt.Errorf("accounts: scan user: %w", err)
		}
		pos, ok := index[accountID]
		if !ok {
			status := "active"
			var deleted time.Time
			if deletedAt.Valid {
				status = "deleted"
				deleted = deletedAt.Time.UTC()
			}
			out = append(out, Account{
				ID:          accountID,
				Name:        name,
				Email:       email,
				AvatarURL:   avatarURL,
				Status:      status,
				DeletedAt:   deleted,
				CreatedAt:   createdAt.UTC(),
				UpdatedAt:   updatedAt.UTC(),
				Memberships: []Membership{},
			})
			pos = len(out) - 1
			index[accountID] = pos
		}
		if memberID.Valid && workspaceID.Valid {
			membership := Membership{
				MemberID:      memberID.String,
				WorkspaceID:   workspaceID.String,
				WorkspaceName: workspaceName.String,
				Role:          role.String,
			}
			if memberCreatedAt.Valid {
				membership.CreatedAt = memberCreatedAt.Time.UTC()
			}
			out[pos].Memberships = append(out[pos].Memberships, membership)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("accounts: iterate users: %w", err)
	}
	return out, nil
}

// SoftDeleteAccount tombstones one user in a single transaction, mirroring
// Multica's own account-deletion tombstone and revoking its credentials while
// keeping the user row, authored content and memberships intact.
func (s *PGStore) SoftDeleteAccount(ctx context.Context, cfg version.DBConfig, userID, confirmEmail string, now time.Time) (Account, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	db, err := s.open(ctx, cfg)
	if err != nil {
		return Account{}, fmt.Errorf("accounts: open instance database: %w", err)
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("accounts: begin soft delete tx: %w", err)
	}
	defer tx.Rollback()

	var currentEmail string
	var deletedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT email, deleted_at FROM "user" WHERE id = $1::uuid FOR UPDATE`, userID).Scan(&currentEmail, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("accounts: lock user: %w", err)
	}
	if deletedAt.Valid {
		return Account{}, ErrAccountAlreadyDeleted
	}
	if !strings.EqualFold(strings.TrimSpace(currentEmail), strings.TrimSpace(confirmEmail)) {
		return Account{}, ErrEmailMismatch
	}

	now = now.UTC()
	result, err := tx.ExecContext(ctx, `
		UPDATE "user" SET
			deleted_at = $2,
			name = '',
			email = 'deleted-' || id::text || '@deleted.invalid',
			avatar_url = NULL,
			profile_description = '',
			onboarding_questionnaire = '{}'::jsonb,
			cloud_waitlist_email = NULL,
			cloud_waitlist_reason = NULL,
			language = NULL,
			timezone = NULL,
			starter_content_state = NULL,
			whats_new_seen_version = NULL,
			github_user_id = NULL,
			github_login = NULL,
			git_name = NULL,
			git_email = NULL,
			updated_at = $2
		WHERE id = $1::uuid AND deleted_at IS NULL`, userID, now)
	if err != nil {
		return Account{}, fmt.Errorf("accounts: tombstone user: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Account{}, fmt.Errorf("accounts: tombstone rows affected: %w", err)
	}
	if affected == 0 {
		return Account{}, ErrAccountAlreadyDeleted
	}

	credentialStatements := []string{
		`DELETE FROM personal_access_token WHERE user_id = $1::uuid`,
		`DELETE FROM task_token WHERE user_id = $1::uuid`,
		`DELETE FROM daemon_token WHERE owner_id = $1::uuid`,
		`DELETE FROM cli_login_code WHERE user_id = $1::uuid`,
		`DELETE FROM mcp_oauth_auth_code WHERE user_id = $1::uuid`,
		`DELETE FROM mcp_oauth_token WHERE user_id = $1::uuid`,
		`DELETE FROM mcp_oauth_grant WHERE user_id = $1::uuid`,
	}
	for _, statement := range credentialStatements {
		if _, err := tx.ExecContext(ctx, statement, userID); err != nil {
			return Account{}, fmt.Errorf("accounts: revoke credentials: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("accounts: commit soft delete: %w", err)
	}
	return Account{ID: userID, Status: "deleted", DeletedAt: now}, nil
}
