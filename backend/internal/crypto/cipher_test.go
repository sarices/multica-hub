package crypto

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	cipher, err := NewCipher(testKey())
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	plaintext := "mca_pat_super-secret-值🔐"
	aad := []byte("multica-hub:instance:abc:owner_pat")

	first, err := cipher.Encrypt(plaintext, aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	second, err := cipher.Encrypt(plaintext, aad)
	if err != nil {
		t.Fatalf("Encrypt second: %v", err)
	}
	if !strings.HasPrefix(first, "v1:") {
		t.Fatalf("token missing version prefix: %q", first)
	}
	if strings.Contains(first, plaintext) {
		t.Fatal("ciphertext must not contain plaintext")
	}
	if first == second {
		t.Fatal("encryption must use a fresh nonce per call")
	}

	decrypted, err := cipher.Decrypt(first, aad)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if decrypted != plaintext {
		t.Fatalf("Decrypt = %q, want %q", decrypted, plaintext)
	}
}

func TestDecryptRejectsTamperingWrongAADAndWrongKey(t *testing.T) {
	cipher, err := NewCipher(testKey())
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	aad := []byte("aad")
	token, err := cipher.Encrypt("secret", aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, tokenPrefix))
	if err != nil {
		t.Fatalf("decode token: %v", err)
	}
	raw[nonceSize] ^= 0xff
	tampered := tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	if _, err := cipher.Decrypt(tampered, aad); err == nil {
		t.Fatal("expected tampered ciphertext to fail")
	}
	if _, err := cipher.Decrypt(token, []byte("other-aad")); err == nil {
		t.Fatal("expected wrong AAD to fail")
	}

	otherKey := testKey()
	otherKey[0] ^= 0xff
	otherCipher, err := NewCipher(otherKey)
	if err != nil {
		t.Fatalf("NewCipher other: %v", err)
	}
	if _, err := otherCipher.Decrypt(token, aad); err == nil {
		t.Fatal("expected wrong key to fail")
	}
}

func TestEmptyPlaintextProducesEmptyToken(t *testing.T) {
	cipher, err := NewCipher(testKey())
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	token, err := cipher.Encrypt("", nil)
	if err != nil {
		t.Fatalf("Encrypt empty: %v", err)
	}
	if token != "" {
		t.Fatalf("expected empty token, got %q", token)
	}
	plaintext, err := cipher.Decrypt("", nil)
	if err != nil {
		t.Fatalf("Decrypt empty: %v", err)
	}
	if plaintext != "" {
		t.Fatalf("expected empty plaintext, got %q", plaintext)
	}
}

func TestDecryptRejectsMalformedToken(t *testing.T) {
	cipher, err := NewCipher(testKey())
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	cases := []string{"plain-secret", "v1:", "v1:not-base64!!", "v2:" + strings.Repeat("A", 40)}
	for _, token := range cases {
		if _, err := cipher.Decrypt(token, nil); err == nil {
			t.Fatalf("expected malformed token %q to fail", token)
		}
	}
}

func TestParseKey(t *testing.T) {
	key := testKey()
	valid := []string{
		hex.EncodeToString(key),
		base64.StdEncoding.EncodeToString(key),
		base64.RawStdEncoding.EncodeToString(key),
		base64.URLEncoding.EncodeToString(key),
	}
	for _, raw := range valid {
		parsed, err := ParseKey(raw)
		if err != nil {
			t.Fatalf("ParseKey(%q): %v", raw, err)
		}
		if len(parsed) != 32 {
			t.Fatalf("ParseKey(%q) length = %d", raw, len(parsed))
		}
	}
	invalid := []string{"", "short", strings.Repeat("a", 62), strings.Repeat("z", 64)}
	for _, raw := range invalid {
		if _, err := ParseKey(raw); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("ParseKey(%q) error = %v, want ErrInvalidKey", raw, err)
		}
	}
}

func TestLoadOrCreateKeyGeneratesAndReusesKeyFile(t *testing.T) {
	dataDir := t.TempDir()
	keyFile := filepath.Join(dataDir, "master.key")

	first, err := LoadOrCreateKey("", keyFile, dataDir)
	if err != nil {
		t.Fatalf("LoadOrCreateKey first: %v", err)
	}
	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key file permissions = %o, want 600", info.Mode().Perm())
	}
	second, err := LoadOrCreateKey("", keyFile, dataDir)
	if err != nil {
		t.Fatalf("LoadOrCreateKey second: %v", err)
	}

	token, err := first.Encrypt("secret", []byte("aad"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	plaintext, err := second.Decrypt(token, []byte("aad"))
	if err != nil {
		t.Fatalf("Decrypt with reloaded key: %v", err)
	}
	if plaintext != "secret" {
		t.Fatalf("plaintext = %q, want secret", plaintext)
	}
}

func TestLoadOrCreateKeyPrefersExplicitKey(t *testing.T) {
	explicit := strings.Repeat("ab", 32)
	cipher, err := LoadOrCreateKey(explicit, "", t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	expected, err := NewCipherFromKeyString(explicit)
	if err != nil {
		t.Fatalf("NewCipherFromKeyString: %v", err)
	}
	token, err := cipher.Encrypt("secret", nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if plaintext, err := expected.Decrypt(token, nil); err != nil || plaintext != "secret" {
		t.Fatalf("explicit key mismatch: plaintext=%q err=%v", plaintext, err)
	}
	if _, err := LoadOrCreateKey("not-a-valid-key", "", t.TempDir()); err == nil {
		t.Fatal("expected invalid explicit key to fail")
	}
}
