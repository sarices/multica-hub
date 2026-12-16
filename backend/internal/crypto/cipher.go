package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	keySize     = 32
	nonceSize   = 12
	tokenPrefix = "v1:"
)

var (
	// ErrInvalidKey is returned when the supplied encryption key cannot be decoded
	// into exactly 32 bytes.
	ErrInvalidKey = errors.New("encryption key must be 32 bytes encoded as hex or base64")
	// ErrInvalidToken is returned when a stored ciphertext token is malformed.
	ErrInvalidToken = errors.New("invalid ciphertext token")
)

// Cipher encrypts and decrypts secret values with AES-256-GCM.
// Ciphertext tokens are self-describing ("v1:" + base64url(nonce || ciphertext))
// so the key can be rotated in the future without ambiguity.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher constructs a Cipher from a raw 32-byte key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("%w: got %d bytes", ErrInvalidKey, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}
	aead, err := cipher.NewGCMWithNonceSize(block, nonceSize)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// NewCipherFromKeyString decodes a hex or base64 encoded 32-byte key.
func NewCipherFromKeyString(raw string) (*Cipher, error) {
	key, err := ParseKey(raw)
	if err != nil {
		return nil, err
	}
	return NewCipher(key)
}

// ParseKey decodes a 32-byte key from hex or base64.
func ParseKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrInvalidKey
	}
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == keySize {
		return decoded, nil
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, encoding := range encodings {
		if decoded, err := encoding.DecodeString(raw); err == nil && len(decoded) == keySize {
			return decoded, nil
		}
	}
	return nil, ErrInvalidKey
}

// LoadOrCreateKey resolves the master key. Priority: rawKey (HUB_ENCRYPTION_KEY),
// existing key file (HUB_ENCRYPTION_KEY_FILE), then a generated 0600 key file in
// dataDir. The generated file is intended for local development and single-host
// deployments; production should inject HUB_ENCRYPTION_KEY from a secret store.
func LoadOrCreateKey(rawKey, keyFile, dataDir string) (*Cipher, error) {
	if rawKey != "" {
		return NewCipherFromKeyString(rawKey)
	}
	if keyFile == "" {
		keyFile = filepath.Join(dataDir, "master.key")
	}
	if data, err := os.ReadFile(keyFile); err == nil {
		return NewCipherFromKeyString(strings.TrimSpace(string(data)))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read encryption key file: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
		return nil, fmt.Errorf("create key directory: %w", err)
	}
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate encryption key: %w", err)
	}
	file, err := os.OpenFile(keyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			data, readErr := os.ReadFile(keyFile)
			if readErr != nil {
				return nil, fmt.Errorf("read encryption key file: %w", readErr)
			}
			return NewCipherFromKeyString(strings.TrimSpace(string(data)))
		}
		return nil, fmt.Errorf("create encryption key file: %w", err)
	}
	if _, err := file.WriteString(base64.RawStdEncoding.EncodeToString(key) + "\n"); err != nil {
		file.Close()
		return nil, fmt.Errorf("write encryption key file: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close encryption key file: %w", err)
	}
	return NewCipher(key)
}

// Encrypt seals plaintext with AES-256-GCM. The aad value binds the ciphertext
// to a specific record and field so tokens cannot be swapped between rows.
// An empty plaintext produces an empty token.
func (c *Cipher) Encrypt(plaintext string, aad []byte) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), aad)
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a token produced by Encrypt. An empty token yields an empty
// plaintext.
func (c *Cipher) Decrypt(token string, aad []byte) (string, error) {
	if token == "" {
		return "", nil
	}
	if !strings.HasPrefix(token, tokenPrefix) {
		return "", ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, tokenPrefix))
	if err != nil || len(raw) < nonceSize+c.aead.Overhead() {
		return "", ErrInvalidToken
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plaintext), nil
}
