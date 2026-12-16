package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	tokenBytes    = 32
	TokenFileName = "auth-token"
)

// TokenFilePath returns the path where the generated auth token is persisted.
func TokenFilePath(dataDir string) string {
	if dataDir == "" {
		dataDir = "."
	}
	return filepath.Join(dataDir, TokenFileName)
}

// LoadOrCreateToken resolves the auth token. Priority: configured token
// (HUB_AUTH_TOKEN), existing <dataDir>/auth-token file, then a freshly
// generated 32-byte random token saved with 0600 permissions. The generated
// flag is true only when this call created a new token, so callers can log it
// exactly once on first startup.
func LoadOrCreateToken(configured, dataDir string) (token string, generated bool, err error) {
	if configured = strings.TrimSpace(configured); configured != "" {
		return configured, false, nil
	}

	path := TokenFilePath(dataDir)
	if data, readErr := os.ReadFile(path); readErr == nil {
		existing := strings.TrimSpace(string(data))
		if existing == "" {
			return "", false, fmt.Errorf("auth token file %q is empty", path)
		}
		return existing, false, nil
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return "", false, fmt.Errorf("read auth token file: %w", readErr)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", false, fmt.Errorf("create auth token directory: %w", err)
	}
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", false, fmt.Errorf("generate auth token: %w", err)
	}
	token = hex.EncodeToString(raw)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return "", false, fmt.Errorf("read auth token file: %w", readErr)
			}
			existing := strings.TrimSpace(string(data))
			if existing == "" {
				return "", false, fmt.Errorf("auth token file %q is empty", path)
			}
			return existing, false, nil
		}
		return "", false, fmt.Errorf("create auth token file: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return "", false, fmt.Errorf("set auth token file permissions: %w", err)
	}
	if _, err := file.WriteString(token + "\n"); err != nil {
		file.Close()
		return "", false, fmt.Errorf("write auth token file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", false, fmt.Errorf("close auth token file: %w", err)
	}
	return token, true, nil
}
