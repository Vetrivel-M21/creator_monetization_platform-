package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

const encPrefix = "enc:v1:"

var (
	devFallbackKey [32]byte
	devKeyOnce     bool
)

func getKey() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("KYC_ENCRYPTION_KEY"))
	if raw == "" {
		if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
			return nil, errors.New("KYC_ENCRYPTION_KEY is required in production")
		}
		if !devKeyOnce {
			if _, err := rand.Read(devFallbackKey[:]); err != nil {
				return nil, err
			}
			devKeyOnce = true
			log.Println("[KYCCrypto] WARNING: KYC_ENCRYPTION_KEY unset; using ephemeral dev key")
		}
		return devFallbackKey[:], nil
	}

	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	// Derive a deterministic 32-byte key from a passphrase.
	sum := sha256.Sum256([]byte(raw))
	return sum[:], nil
}

// ValidateKeyAtStartup ensures KYC_ENCRYPTION_KEY is configured properly in production.
func ValidateKeyAtStartup() error {
	_, err := getKey()
	return err
}

// Encrypt encrypts plaintext using AES-256-GCM and returns a versioned string ("enc:v1:<base64>").
func Encrypt(plaintext string) (string, error) {
	plaintext = strings.TrimSpace(plaintext)
	if plaintext == "" {
		return "", nil
	}
	if strings.HasPrefix(plaintext, encPrefix) {
		return plaintext, nil
	}
	key, err := getKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(ct), nil
}

// Decrypt decrypts a versioned AES-256-GCM string. Legacy unencrypted strings
// (without "enc:v1:") are returned as-is so existing rows remain readable until re-saved.
func Decrypt(ciphertext string) (string, error) {
	ciphertext = strings.TrimSpace(ciphertext)
	if ciphertext == "" || !strings.HasPrefix(ciphertext, encPrefix) {
		return ciphertext, nil
	}
	key, err := getKey()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decoding kyc ciphertext: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("kyc ciphertext too short")
	}
	pt, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypting kyc value: %w", err)
	}
	return string(pt), nil
}

// MaskAadhaar masks all but the last 4 digits of an Aadhaar number.
func MaskAadhaar(v string) string {
	v = strings.TrimSpace(v)
	if len(v) <= 4 {
		return strings.Repeat("X", len(v))
	}
	return strings.Repeat("X", len(v)-4) + v[len(v)-4:]
}

// MaskPAN masks the middle characters of a PAN number (e.g. AB*****34F).
func MaskPAN(v string) string {
	v = strings.TrimSpace(v)
	if len(v) < 6 {
		return strings.Repeat("*", len(v))
	}
	return v[:2] + strings.Repeat("*", len(v)-5) + v[len(v)-3:]
}

// MaskBankAccount masks all but the last 4 digits of a bank account number.
func MaskBankAccount(v string) string {
	v = strings.TrimSpace(v)
	if len(v) <= 4 {
		return strings.Repeat("*", len(v))
	}
	return strings.Repeat("*", len(v)-4) + v[len(v)-4:]
}

