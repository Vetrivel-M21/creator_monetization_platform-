package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/logger"
	"creator-monetization-backend/models"

	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const UserContextKey contextKey = "user_claims"

var (
	ephemeralDevSecret []byte
)

type Claims struct {
	UserID string          `json:"user_id"`
	Email  string          `json:"email"`
	Role   models.UserRole `json:"role"`
	jwt.RegisteredClaims
}

// ValidateJWTSecret ensures a strong JWT_SECRET is configured in production.
func ValidateJWTSecret() error {
	secret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
		if len(secret) < 32 {
			return errors.New("JWT_SECRET must be set to at least 32 characters in production")
		}
	}
	return nil
}

func GetJWTSecret() []byte {
	secret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if secret != "" {
		return []byte(secret)
	}
	if len(ephemeralDevSecret) == 0 {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			log.Fatalf("[Auth] failed to generate ephemeral dev JWT secret: %v", err)
		}
		ephemeralDevSecret = []byte(hex.EncodeToString(buf))
		log.Println("[Auth] WARNING: JWT_SECRET unset; using ephemeral dev secret")
	}
	return ephemeralDevSecret
}

func GenerateToken(user *models.User) (string, error) {
	claims := &Claims{
		UserID: user.ID,
		Email:  user.Email,
		Role:   user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(GetJWTSecret())
}

// RequestLogger logs incoming HTTP requests without sensitive headers or bodies.
func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		duration := time.Since(start)
		if logger.InfoLogger != nil {
			logger.InfoLogger.Printf("METHOD=%s PATH=%s IP=%s DURATION=%v", r.Method, r.URL.Path, clientIP(r), duration)
		}
	})
}

// extractClaimsFromRequest parses and strictly verifies an HS256 Bearer JWT.
func extractClaimsFromRequest(r *http.Request) *Claims {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
		return nil
	}
	tokenString := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if tokenString == "" {
		return nil
	}

	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return GetJWTSecret(), nil
	})
	if err == nil && token.Valid && claims.UserID != "" {
		return claims
	}
	return nil
}

// OptionalAuth attaches user claims to the request context when a valid Bearer token is provided,
// without rejecting unauthenticated requests.
func OptionalAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if claims := extractClaimsFromRequest(r); claims != nil {
			ctx := context.WithValue(r.Context(), UserContextKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAuth strictly validates the JWT Bearer token and checks live account status/role
// against the database so deleted, suspended, rejected, or demoted users lose access immediately.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := extractClaimsFromRequest(r)
		if claims == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Authorization token missing or invalid. Please sign in."}`))
			return
		}

		if database.DB != nil {
			var isActive int
			var accountStatus, roleStr string
			err := database.DB.QueryRowContext(r.Context(),
				"SELECT COALESCE(is_active, 0), COALESCE(account_status, 'active'), COALESCE(role, 'user') FROM users WHERE id = ?",
				claims.UserID,
			).Scan(&isActive, &accountStatus, &roleStr)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"Account no longer exists. Please sign in again."}`))
				return
			}
			if isActive != 1 || accountStatus == "suspended" || accountStatus == "rejected" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"Account is suspended, rejected, or deactivated."}`))
				return
			}
			claims.Role = models.UserRole(roleStr)
		} else if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"authentication service temporarily unavailable"}`))
			return
		}

		ctx := context.WithValue(r.Context(), UserContextKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireAdmin verifies that the authenticated user possesses the 'admin' role.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := r.Context().Value(UserContextKey).(*Claims)
		if !ok || claims.Role != models.RoleAdmin {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"forbidden: administrator access required"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func GetUserFromContext(r *http.Request) *Claims {
	if claims, ok := r.Context().Value(UserContextKey).(*Claims); ok {
		return claims
	}
	return nil
}
