package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"creator-monetization-backend/middleware"
	kycCrypto "creator-monetization-backend/services/crypto"
)

func TestMockAndForgedTokensRejected(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-with-at-least-32-characters-123456")
	badTokens := []string{
		"",
		"admin_jwt_fake",
		"admin_demo",
		"armss_jwt_fake",
		"creator_demo",
		"demo_token",
	}

	protected := middleware.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, tok := range badTokens {
		for _, path := range []string{"/api/user/profile", "/api/videos/upload"} {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			if tok != "" {
				req.Header.Set("Authorization", "Bearer "+tok)
			}
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("path=%s token=%q expected 401, got %d", path, tok, rec.Code)
			}
		}
	}
}

func TestKYCEncryptDecryptAndMask(t *testing.T) {
	t.Setenv("KYC_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	for _, plain := range []string{"123456789012", "ABCDE1234F", "98765432109876"} {
		enc, err := kycCrypto.Encrypt(plain)
		if err != nil {
			t.Fatalf("Encrypt(%q) failed: %v", plain, err)
		}
		if !strings.HasPrefix(enc, "enc:v1:") || enc == plain {
			t.Fatalf("expected versioned ciphertext, got %q", enc)
		}
		dec, err := kycCrypto.Decrypt(enc)
		if err != nil || dec != plain {
			t.Fatalf("Decrypt failed: got=%q err=%v want=%q", dec, err, plain)
		}
	}

	// Legacy plaintext passes through safely
	if dec, err := kycCrypto.Decrypt("ABCDE1234F"); err != nil || dec != "ABCDE1234F" {
		t.Errorf("legacy decrypt failed: got=%q err=%v", dec, err)
	}

	if got := kycCrypto.MaskAadhaar("123456789012"); got != "XXXXXXXX9012" {
		t.Errorf("MaskAadhaar=%q", got)
	}
	if got := kycCrypto.MaskPAN("ABCDE1234F"); got != "AB*****34F" {
		t.Errorf("MaskPAN=%q", got)
	}
	if got := kycCrypto.MaskBankAccount("987654321098"); got != "********1098" {
		t.Errorf("MaskBankAccount=%q", got)
	}
}

func TestRateLimiterBlocksAfterThreshold(t *testing.T) {
	rl := middleware.NewRateLimiter()
	for i := 0; i < 3; i++ {
		if !rl.Allow("login:1.2.3.4", 3, time.Minute) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if rl.Allow("login:1.2.3.4", 3, time.Minute) {
		t.Errorf("4th request should be blocked")
	}
}

func TestValidateProductionSecrets(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_SECRET", "short")
	if err := middleware.ValidateJWTSecret(); err == nil {
		t.Errorf("expected error for short JWT_SECRET in production")
	}
	t.Setenv("JWT_SECRET", "this-is-a-secure-32-plus-char-production-secret")
	if err := middleware.ValidateJWTSecret(); err != nil {
		t.Errorf("unexpected error for strong JWT_SECRET: %v", err)
	}

	t.Setenv("KYC_ENCRYPTION_KEY", "")
	if err := kycCrypto.ValidateKeyAtStartup(); err == nil {
		t.Errorf("expected error for missing KYC_ENCRYPTION_KEY in production")
	}
}

