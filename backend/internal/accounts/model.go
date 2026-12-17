// Package accounts implements P1 site-wide account management backed by a
// direct read/write connection to each managed Multica instance's PostgreSQL
// database (the Multica REST API has no /api/users endpoint).
package accounts

import (
	"errors"
	"time"
)

var (
	// ErrAccountNotFound means no user row exists for the requested id.
	ErrAccountNotFound = errors.New("account not found")
	// ErrAccountAlreadyDeleted means the user row already has deleted_at set.
	ErrAccountAlreadyDeleted = errors.New("account already deleted")
	// ErrEmailMismatch means the confirmation email does not match the
	// account's current email address.
	ErrEmailMismatch = errors.New("confirmation email does not match account")
)

// Membership is one workspace member row belonging to an account.
type Membership struct {
	MemberID      string    `json:"member_id"`
	WorkspaceID   string    `json:"workspace_id"`
	WorkspaceName string    `json:"workspace_name,omitempty"`
	Role          string    `json:"role"`
	CreatedAt     time.Time `json:"created_at"`
}

// Account is the site-wide view of one Multica user and its workspace
// memberships. Soft-deleted accounts keep their row with status "deleted".
type Account struct {
	ID           string       `json:"id"`
	InstanceID   string       `json:"instance_id"`
	InstanceName string       `json:"instance_name"`
	Name         string       `json:"name"`
	Email        string       `json:"email"`
	AvatarURL    string       `json:"avatar_url,omitempty"`
	Status       string       `json:"status"`
	DeletedAt    time.Time    `json:"deleted_at,omitzero"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Memberships  []Membership `json:"memberships"`
}

// AccountQuery filters accounts inside one instance's PostgreSQL query.
type AccountQuery struct {
	Search string
	Status string
}

// ListFilter filters and paginates the cross-instance account list.
type ListFilter struct {
	InstanceIDs  []string
	WorkspaceIDs []string
	Roles        []string
	Statuses     []string
	Search       string
	Limit        int
	Offset       int
}

// InstanceError describes an instance whose accounts could not be loaded.
type InstanceError struct {
	InstanceID   string `json:"instance_id"`
	InstanceName string `json:"instance_name"`
	Code         string `json:"code"`
	Message      string `json:"message"`
}

// GateInfo is the version-gate state for one instance.
type GateInfo struct {
	Known       bool
	Supported   bool
	Unsupported bool
	Err         string
}
