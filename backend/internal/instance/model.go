package instance

import (
	"fmt"
	"strings"
	"time"
)

// Instance is the persisted representation of a registered Multica instance.
// Secret fields hold AES-256-GCM ciphertext and are never serialized to JSON.
type Instance struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	APIURL               string    `json:"api_url"`
	OwnerPATCiphertext   string    `json:"-"`
	DBHost               string    `json:"db_host"`
	DBPort               int       `json:"db_port"`
	DBName               string    `json:"db_name"`
	DBUser               string    `json:"db_user"`
	DBPasswordCiphertext string    `json:"-"`
	DBSSLMode            string    `json:"db_sslmode"`
	Version              string    `json:"version"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// View is the frontend-safe representation of an instance. It deliberately
// contains no secret material — only presence flags for write-only secrets.
type View struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	APIURL        string    `json:"api_url"`
	DBHost        string    `json:"db_host"`
	DBPort        int       `json:"db_port"`
	DBName        string    `json:"db_name"`
	DBUser        string    `json:"db_user"`
	DBSSLMode     string    `json:"db_sslmode"`
	Version       string    `json:"version"`
	HasOwnerPAT   bool      `json:"has_owner_pat"`
	HasDBPassword bool      `json:"has_db_password"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// View converts a persisted instance into its sanitized API representation.
func (i *Instance) View() View {
	return View{
		ID:            i.ID,
		Name:          i.Name,
		APIURL:        i.APIURL,
		DBHost:        i.DBHost,
		DBPort:        i.DBPort,
		DBName:        i.DBName,
		DBUser:        i.DBUser,
		DBSSLMode:     i.DBSSLMode,
		Version:       i.Version,
		HasOwnerPAT:   i.OwnerPATCiphertext != "",
		HasDBPassword: i.DBPasswordCiphertext != "",
		CreatedAt:     i.CreatedAt,
		UpdatedAt:     i.UpdatedAt,
	}
}

// CreateInput is the request payload for POST /api/instances.
type CreateInput struct {
	Name       string `json:"name"`
	APIURL     string `json:"api_url"`
	OwnerPAT   string `json:"owner_pat"`
	DBHost     string `json:"db_host"`
	DBPort     int    `json:"db_port"`
	DBName     string `json:"db_name"`
	DBUser     string `json:"db_user"`
	DBPassword string `json:"db_password"`
	DBSSLMode  string `json:"db_sslmode"`
	Version    string `json:"version"`
}

// UpdateInput is the request payload for PUT/PATCH /api/instances/{id}.
// Omitted fields stay unchanged. For owner_pat and db_password, an omitted,
// null or empty value preserves the stored secret; a non-empty value rotates it.
type UpdateInput struct {
	Name       *string `json:"name"`
	APIURL     *string `json:"api_url"`
	OwnerPAT   *string `json:"owner_pat"`
	DBHost     *string `json:"db_host"`
	DBPort     *int    `json:"db_port"`
	DBName     *string `json:"db_name"`
	DBUser     *string `json:"db_user"`
	DBPassword *string `json:"db_password"`
	DBSSLMode  *string `json:"db_sslmode"`
	Version    *string `json:"version"`
}

// Credentials carries decrypted secrets for in-process backend consumers
// (Multica API client and database version detection). It must never be
// serialized into an HTTP response.
type Credentials struct {
	OwnerPAT   string
	DBPassword string
}

// ValidationError lists per-field validation failures.
type ValidationError struct {
	Fields map[string]string
}

// VersionError is returned when an instance database cannot be accepted by the
// Multica version gate (unsupported schema or unreachable database).
type VersionError struct {
	Code    string
	Message string
}

func (e *VersionError) Error() string {
	return e.Message
}

func (e *ValidationError) Error() string {
	if len(e.Fields) == 0 {
		return "validation failed"
	}
	parts := make([]string, 0, len(e.Fields))
	for field, reason := range e.Fields {
		parts = append(parts, fmt.Sprintf("%s %s", field, reason))
	}
	return "validation failed: " + strings.Join(parts, "; ")
}
