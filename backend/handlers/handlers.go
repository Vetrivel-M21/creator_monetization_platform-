package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/logger"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"
	kycCrypto "creator-monetization-backend/services/crypto"
	emailService "creator-monetization-backend/services/email"
	"creator-monetization-backend/services/playback"
	"creator-monetization-backend/services/push"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

var PushSvc *push.Service

func jsonResponse(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func jsonError(w http.ResponseWriter, status int, message string) {
	jsonResponse(w, status, map[string]string{"error": message})
}

func randomID(prefix string) string {
	bytes := make([]byte, 8)
	_, _ = rand.Read(bytes)
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(bytes))
}

func generateNumericOTP() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	n := (int(b[0])<<16 | int(b[1])<<8 | int(b[2])) % 900000 + 100000
	return fmt.Sprintf("%06d", n)
}

// ─────────────────────────────────────────────────────────────────────────────
// OTP & Auth Store
// ─────────────────────────────────────────────────────────────────────────────

const maxOTPAttempts = 5

type OTPRecord struct {
	Code      string
	Purpose   string
	Attempts  int
	ExpiresAt time.Time
	Verified  bool
}

var (
	otpMutex           sync.RWMutex
	otpStore           = make(map[string]OTPRecord)
	passwordResetMutex sync.RWMutex
	passwordResetStore = make(map[string]OTPRecord)
)

func pruneExpiredOTPs(store map[string]OTPRecord, now time.Time) {
	for k, v := range store {
		if now.After(v.ExpiresAt) {
			delete(store, k)
		}
	}
}

func verifyOTPCode(store map[string]OTPRecord, mu *sync.RWMutex, email, purpose, code string) bool {
	mu.Lock()
	defer mu.Unlock()
	now := time.Now()
	pruneExpiredOTPs(store, now)
	rec, ok := store[email]
	if !ok || now.After(rec.ExpiresAt) || rec.Purpose != purpose {
		return false
	}
	if rec.Code != code {
		rec.Attempts++
		if rec.Attempts >= maxOTPAttempts {
			delete(store, email)
		} else {
			store[email] = rec
		}
		return false
	}
	delete(store, email)
	return true
}

func SendEmailOTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email   string `json:"email"`
		Purpose string `json:"purpose"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		jsonError(w, http.StatusBadRequest, "a valid email address is required")
		return
	}
	purpose := strings.ToLower(strings.TrimSpace(req.Purpose))
	if purpose != "delete_account" {
		purpose = "login"
	}

	code := generateNumericOTP()
	now := time.Now()
	otpMutex.Lock()
	pruneExpiredOTPs(otpStore, now)
	otpStore[email] = OTPRecord{
		Code:      code,
		Purpose:   purpose,
		Attempts:  0,
		ExpiresAt: now.Add(15 * time.Minute),
		Verified:  false,
	}
	otpMutex.Unlock()

	// Never log OTP verification codes.
	logger.LogAction("system", "otp_dispatched", email, "Verification code dispatched ("+purpose+")")

	// Dispatch email asynchronously via Bird API
	go func(targetEmail, targetCode string) {
		if err := emailService.SendVerificationOTP(targetEmail, targetCode); err != nil {
			logger.LogAction("system", "bird_email_error", targetEmail, err.Error())
		}
	}(email, code)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "success",
		"message": fmt.Sprintf("6-digit verification code sent to %s", email),
		"email":   email,
	})
}

func ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		jsonError(w, http.StatusBadRequest, "a valid email address is required")
		return
	}

	var userID string
	err := database.DB.QueryRowContext(r.Context(), `
		SELECT id FROM users WHERE LOWER(TRIM(email)) = ?
	`, email).Scan(&userID)
	if err == nil && userID != "" {
		code := generateNumericOTP()
		now := time.Now()
		passwordResetMutex.Lock()
		pruneExpiredOTPs(passwordResetStore, now)
		passwordResetStore[email] = OTPRecord{
			Code:      code,
			Purpose:   "reset_password",
			Attempts:  0,
			ExpiresAt: now.Add(15 * time.Minute),
			Verified:  false,
		}
		passwordResetMutex.Unlock()

		logger.LogAction(userID, "password_reset_requested", email, "Password reset code dispatched")
		go func(targetEmail, targetCode string) {
			if sendErr := emailService.SendVerificationOTP(targetEmail, targetCode); sendErr != nil {
				logger.LogAction("system", "password_reset_email_error", targetEmail, sendErr.Error())
			}
		}(email, code)
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "success",
		"message": "If an account exists for that email, a 6-digit reset code has been sent.",
		"email":   email,
	})
}

func ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	code := strings.TrimSpace(req.Code)
	if email == "" || !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		jsonError(w, http.StatusBadRequest, "a valid email address is required")
		return
	}
	if len(code) != 6 {
		jsonError(w, http.StatusBadRequest, "6-digit reset code is required")
		return
	}
	if len(req.NewPassword) < 6 {
		jsonError(w, http.StatusBadRequest, "password must be at least 6 characters")
		return
	}

	if !verifyOTPCode(passwordResetStore, &passwordResetMutex, email, "reset_password", code) {
		jsonError(w, http.StatusUnauthorized, "invalid or expired reset code")
		return
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to update password")
		return
	}

	res, err := database.DB.ExecContext(r.Context(), `
		UPDATE users SET password_hash = ?, updated_at = ? WHERE LOWER(TRIM(email)) = ?
	`, string(hashed), time.Now(), email)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		jsonError(w, http.StatusNotFound, "account not found")
		return
	}

	logger.LogAction("system", "password_reset_success", email, "Password updated via email reset code")
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "success",
		"message": "Password updated successfully. You can now sign in.",
	})
}

func parseDBTime(v interface{}) time.Time {
	if v == nil {
		return time.Now()
	}
	switch val := v.(type) {
	case time.Time:
		return val
	case []byte:
		return parseDBTimeString(string(val))
	case string:
		return parseDBTimeString(val)
	}
	return time.Now()
}

func parseDBTimeString(val string) time.Time {
	val = strings.TrimSpace(val)
	if val == "" {
		return time.Now()
	}
	if idx := strings.Index(val, " m="); idx != -1 {
		val = val[:idx]
	}
	val = strings.TrimSpace(val)
	layouts := []string{
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999 -07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, val); err == nil {
			return t
		}
	}
	return time.Now()
}

func ensureAdminUser(ctx context.Context) {
	// Ensure account_status and other columns exist on users table
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN account_status VARCHAR(32) DEFAULT 'active'")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN age INT DEFAULT 0")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN channel_name VARCHAR(255)")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN channel_logo TEXT")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN channel_description TEXT")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN silver_reward_paid INT DEFAULT 0")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN silver_reward_paid_at DATETIME")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN gold_reward_paid INT DEFAULT 0")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN gold_reward_paid_at DATETIME")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN diamond_reward_paid INT DEFAULT 0")
	_, _ = database.DB.ExecContext(ctx, "ALTER TABLE users ADD COLUMN diamond_reward_paid_at DATETIME")

	var count int
	_ = database.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE LOWER(TRIM(email)) = 'admin@armss.com'").Scan(&count)
	if count > 0 {
		_, _ = database.DB.ExecContext(ctx, "UPDATE users SET role = 'admin', is_active = 1, account_status = 'active' WHERE LOWER(TRIM(email)) = 'admin@armss.com'")
		return
	}
	// Purge any conflicting rows with ID or mobile
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM users WHERE id = 'admin-01' OR LOWER(TRIM(email)) = 'admin@armss.com'")
	_, _ = database.DB.ExecContext(ctx, "UPDATE users SET mobile = NULL WHERE mobile = '9876543210'")

	now := time.Now()
	hashBytes, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	_, err := database.DB.ExecContext(ctx, `
		INSERT INTO users (id, email, mobile, age, password_hash, name, channel_name, channel_logo, channel_description, role, tier, is_active, account_status, wallet_amount, silver_reward_paid, gold_reward_paid, diamond_reward_paid, created_at, updated_at)
		VALUES ('admin-01', 'admin@armss.com', '9876543210', 32, ?, 'ARMSS Administrator', 'ARMSS Media Official', 'https://api.dicebear.com/7.x/bottts/svg?seed=admin', 'Official platform moderation & administration.', 'admin', 'diamond', 1, 'active', 0.0, 1, 1, 1, ?, ?)
	`, string(hashBytes), now, now)
	if err != nil {
		logger.ErrorLogger.Printf("[ensureAdminUser] Failed to insert admin: %v", err)
	}
}

func VerifyEmailOTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		OTP   string `json:"otp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	otp := strings.TrimSpace(req.OTP)

	if !verifyOTPCode(otpStore, &otpMutex, email, "login", otp) {
		jsonError(w, http.StatusBadRequest, "invalid or expired OTP verification code")
		return
	}

	// 1. Explicitly check whether this user already exists in users table
	var userCount int
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users WHERE LOWER(TRIM(email)) = ?", email).Scan(&userCount)
	if userCount == 0 {
		// Truly a new user: verified, proceed to channel setup & registration
		jsonResponse(w, http.StatusOK, map[string]interface{}{
			"status":      "success",
			"is_new_user": true,
			"email":       email,
			"message":     "Email verified successfully. Complete channel profile.",
		})
		return
	}

	// 2. Existing user: scan and login directly
	var u models.User
	var silverPaidInt, goldPaidInt, diamondPaidInt, activeInt int
	var silverPaidAtRaw, goldPaidAtRaw, diamondPaidAtRaw interface{}
	var createdAtRaw, updatedAtRaw interface{}

	err := database.DB.QueryRowContext(r.Context(), `
		SELECT id, COALESCE(email, ''), COALESCE(mobile, ''), COALESCE(age, 0), name, 
		       COALESCE(channel_name, ''), COALESCE(channel_logo, ''), COALESCE(channel_description, ''),
		       role, tier, is_active, COALESCE(account_status, 'active'), COALESCE(suspension_reason, ''),
		       COALESCE(rejection_reason, ''), wallet_amount, 
		       COALESCE(silver_reward_paid, 0), silver_reward_paid_at, 
		       COALESCE(gold_reward_paid, 0), gold_reward_paid_at, 
		       COALESCE(diamond_reward_paid, 0), diamond_reward_paid_at, 
		       created_at, updated_at
		FROM users 
		WHERE LOWER(TRIM(email)) = ?
	`, email).Scan(
		&u.ID, &u.Email, &u.Mobile, &u.Age, &u.Name,
		&u.ChannelName, &u.ChannelLogo, &u.ChannelDescription,
		&u.Role, &u.Tier, &activeInt, &u.AccountStatus, &u.SuspensionReason,
		&u.RejectionReason, &u.WalletAmount, 
		&silverPaidInt, &silverPaidAtRaw,
		&goldPaidInt, &goldPaidAtRaw,
		&diamondPaidInt, &diamondPaidAtRaw,
		&createdAtRaw, &updatedAtRaw,
	)

	if err != nil {
		logger.ErrorLogger.Printf("[VerifyEmailOTP] Error scanning existing user %s: %v", email, err)
		http.Error(w, fmt.Sprintf(`{"error":"failed to load user account: %v"}`, err), http.StatusInternalServerError)
		return
	}

	u.IsActive = (activeInt == 1)
	u.SilverRewardPaid = (silverPaidInt == 1)
	u.GoldRewardPaid = (goldPaidInt == 1)
	u.DiamondRewardPaid = (diamondPaidInt == 1)
	u.CreatedAt = parseDBTime(createdAtRaw)
	u.UpdatedAt = parseDBTime(updatedAtRaw)
	if silverPaidAtRaw != nil {
		t := parseDBTime(silverPaidAtRaw)
		u.SilverRewardPaidAt = &t
	}
	if goldPaidAtRaw != nil {
		t := parseDBTime(goldPaidAtRaw)
		u.GoldRewardPaidAt = &t
	}
	if diamondPaidAtRaw != nil {
		t := parseDBTime(diamondPaidAtRaw)
		u.DiamondRewardPaidAt = &t
	}

	if u.AccountStatus == "suspended" {
		reason := u.SuspensionReason
		if reason == "" {
			reason = "Your account has been temporarily suspended by administrator."
		}
		jsonResponse(w, http.StatusForbidden, map[string]interface{}{"error": "account_suspended", "message": reason})
		return
	}
	if u.AccountStatus == "rejected" {
		reason := u.RejectionReason
		if reason == "" {
			reason = "Your creator application was not approved."
		}
		jsonResponse(w, http.StatusForbidden, map[string]interface{}{"error": "account_rejected", "message": reason})
		return
	}
	if !u.IsActive {
		jsonError(w, http.StatusForbidden, "this account has been deactivated")
		return
	}
	token, _ := middleware.GenerateToken(&u)
	logger.LogAction(u.ID, "login_otp_success", u.ID, fmt.Sprintf("Logged in via OTP (%s)", email))
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":      "success",
		"is_new_user": false,
		"token":       token,
		"user":        u,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Auth Handlers
// ─────────────────────────────────────────────────────────────────────────────

func Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Identifier string `json:"identifier"`
		Email      string `json:"email"`
		Password   string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json payload"}`, http.StatusBadRequest)
		return
	}

	cleanId := strings.TrimSpace(req.Identifier)
	if cleanId == "" {
		cleanId = strings.TrimSpace(req.Email)
	}
	if cleanId == "" || req.Password == "" {
		http.Error(w, `{"error":"identifier (or email) and password are required"}`, http.StatusBadRequest)
		return
	}
	cleanEmail := strings.ToLower(cleanId)

	var u models.User
	var storedHash string
	var silverPaidInt, goldPaidInt, diamondPaidInt, activeInt int
	var silverPaidAtRaw, goldPaidAtRaw, diamondPaidAtRaw interface{}
	var createdAtRaw, updatedAtRaw interface{}

	err := database.DB.QueryRowContext(r.Context(), `
		SELECT id, COALESCE(email, ''), COALESCE(mobile, ''), COALESCE(age, 0), password_hash, name, 
		       COALESCE(channel_name, ''), COALESCE(channel_logo, ''), COALESCE(channel_description, ''),
		       role, tier, is_active, COALESCE(account_status, 'active'), COALESCE(suspension_reason, ''),
		       COALESCE(rejection_reason, ''), wallet_amount, 
		       COALESCE(silver_reward_paid, 0), silver_reward_paid_at, 
		       COALESCE(gold_reward_paid, 0), gold_reward_paid_at, 
		       COALESCE(diamond_reward_paid, 0), diamond_reward_paid_at, 
		       created_at, updated_at
		FROM users 
		WHERE LOWER(TRIM(email)) = ? OR mobile = ?
	`, cleanEmail, cleanId).Scan(
		&u.ID, &u.Email, &u.Mobile, &u.Age, &storedHash, &u.Name,
		&u.ChannelName, &u.ChannelLogo, &u.ChannelDescription,
		&u.Role, &u.Tier, &activeInt, &u.AccountStatus, &u.SuspensionReason,
		&u.RejectionReason, &u.WalletAmount, 
		&silverPaidInt, &silverPaidAtRaw,
		&goldPaidInt, &goldPaidAtRaw,
		&diamondPaidInt, &diamondPaidAtRaw,
		&createdAtRaw, &updatedAtRaw,
	)

	if err != nil {
		logger.ErrorLogger.Printf("[Login] User lookup failed for %s: %v", cleanId, err)
		jsonError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	u.IsActive = (activeInt == 1)
	u.SilverRewardPaid = (silverPaidInt == 1)
	u.GoldRewardPaid = (goldPaidInt == 1)
	u.DiamondRewardPaid = (diamondPaidInt == 1)
	u.CreatedAt = parseDBTime(createdAtRaw)
	u.UpdatedAt = parseDBTime(updatedAtRaw)
	if silverPaidAtRaw != nil {
		t := parseDBTime(silverPaidAtRaw)
		u.SilverRewardPaidAt = &t
	}
	if goldPaidAtRaw != nil {
		t := parseDBTime(goldPaidAtRaw)
		u.GoldRewardPaidAt = &t
	}
	if diamondPaidAtRaw != nil {
		t := parseDBTime(diamondPaidAtRaw)
		u.DiamondRewardPaidAt = &t
	}

	if bcryptErr := bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(req.Password)); bcryptErr != nil {
		jsonError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if u.AccountStatus == "suspended" {
		reason := u.SuspensionReason
		if reason == "" {
			reason = "Your account has been temporarily suspended by administrator."
		}
		logger.LogAction(u.ID, "login_blocked_suspended", u.ID, reason)
		jsonResponse(w, http.StatusForbidden, map[string]interface{}{"error": "account_suspended", "message": reason})
		return
	}

	if u.AccountStatus == "rejected" {
		reason := u.RejectionReason
		if reason == "" {
			reason = "Your creator application was not approved."
		}
		logger.LogAction(u.ID, "login_blocked_rejected", u.ID, reason)
		jsonResponse(w, http.StatusForbidden, map[string]interface{}{"error": "account_rejected", "message": reason})
		return
	}

	if !u.IsActive {
		logger.LogAction(u.ID, "login_blocked", u.ID, "Attempted login on deactivated account")
		http.Error(w, `{"error":"this account has been deactivated by administrator"}`, http.StatusForbidden)
		return
	}

	token, err := middleware.GenerateToken(&u)
	if err != nil {
		http.Error(w, `{"error":"failed to generate token"}`, http.StatusInternalServerError)
		return
	}

	logger.LogAction(u.ID, "login_success", u.ID, fmt.Sprintf("Logged in from %s", r.RemoteAddr))
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status": "success",
		"token":  token,
		"user":   u,
	})
}

func Register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name               string `json:"name"`
		Email              string `json:"email"`
		Mobile             string `json:"mobile"`
		Age                int    `json:"age"`
		ChannelName        string `json:"channel_name"`
		ChannelDescription string `json:"channel_description"`
		Password           string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if len(name) < 2 || len(name) > 60 {
		http.Error(w, `{"error":"name must be between 2 and 60 characters"}`, http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil || !strings.Contains(email, ".") {
			http.Error(w, `{"error":"invalid email address format"}`, http.StatusBadRequest)
			return
		}
	}

	mobile := strings.TrimSpace(req.Mobile)
	if mobile != "" {
		mobileRegex := regexp.MustCompile(`^[6-9]\d{9}$`)
		if !mobileRegex.MatchString(mobile) {
			http.Error(w, `{"error":"mobile must be a valid 10-digit Indian mobile number"}`, http.StatusBadRequest)
			return
		}
	}

	if email == "" && mobile == "" {
		http.Error(w, `{"error":"either email or mobile number is required"}`, http.StatusBadRequest)
		return
	}

	if len(req.Password) < 6 {
		http.Error(w, `{"error":"password must be at least 6 characters"}`, http.StatusBadRequest)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, `{"error":"failed to hash password"}`, http.StatusInternalServerError)
		return
	}

	userID := randomID("usr")
	now := time.Now()
	welcomeBonus := 250.0

	channelName := strings.TrimSpace(req.ChannelName)
	if channelName == "" {
		channelName = name
	}
	defaultAvatar := fmt.Sprintf("https://api.dicebear.com/7.x/bottts/svg?seed=%s", userID)

	var mobileVal interface{}
	if mobile != "" {
		mobileVal = mobile
	}
	var emailVal interface{}
	if email != "" {
		emailVal = email
	}

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to create account")
		return
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO users (id, email, mobile, age, password_hash, name, channel_name, channel_logo, channel_description, role, tier, is_active, account_status, wallet_amount, silver_reward_paid, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'user', 'silver', 1, 'pending_approval', ?, 0, ?, ?)
	`, userID, emailVal, mobileVal, req.Age, string(hashedPassword), name, channelName, defaultAvatar, req.ChannelDescription, welcomeBonus, now, now); err != nil {
		jsonError(w, http.StatusConflict, "user with this email or mobile already exists")
		return
	}

	// Explicitly credit Welcome Bonus once with matching ledger entry inside the signup transaction.
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO wallet_transactions (id, user_id, amount, type, description, balance_after, created_at)
		VALUES (?, ?, ?, 'credit_welcome_bonus', 'First-time registration welcome bonus', ?, ?)
	`, randomID("tx"), userID, welcomeBonus, welcomeBonus, now); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to initialize wallet")
		return
	}

	if err := tx.Commit(); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to finalize registration")
		return
	}

	u := models.User{
		ID:                 userID,
		Email:              email,
		Mobile:             mobile,
		Age:                req.Age,
		Name:               name,
		ChannelName:        channelName,
		ChannelLogo:        defaultAvatar,
		ChannelDescription: req.ChannelDescription,
		Role:               models.RoleUser,
		Tier:               models.TierSilver,
		IsActive:           true,
		AccountStatus:      "pending_approval",
		WalletAmount:       welcomeBonus,
		SilverRewardPaid:   false,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	token, _ := middleware.GenerateToken(&u)
	logger.LogAction(userID, "user_registered", userID, fmt.Sprintf("Registered with ₹%v welcome bonus", welcomeBonus))

	jsonResponse(w, http.StatusCreated, map[string]interface{}{
		"status":  "success",
		"message": "Welcome! ₹250 bonus credited to your wallet.",
		"token":   token,
		"user":    u,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Video & Interaction Handlers
// ─────────────────────────────────────────────────────────────────────────────

func ListVideos(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("category")
	statusFilter := r.URL.Query().Get("status")
	creatorID := r.URL.Query().Get("creator_id")
	if creatorID == "" {
		creatorID = r.URL.Query().Get("user_id")
	}

	query := `
		SELECT v.id, v.user_id, v.creator_name,
		       COALESCE(NULLIF(u.channel_name, ''), NULLIF(u.name, ''), v.creator_name),
		       COALESCE(u.channel_logo, ''),
		       v.creator_tier, v.title, COALESCE(v.description, ''), v.category, COALESCE(v.video_type, 'landscape'),
		       v.duration_minutes, COALESCE(v.video_url, ''), COALESCE(v.hls_url, ''), COALESCE(v.thumbnail_url, ''), v.status, 
		       COALESCE(v.transcode_status, 'ready'), v.views_count, v.likes_count, 
		       v.shares_count, v.comments_count, v.total_watch_mins, v.total_earned, v.created_at, v.updated_at
		FROM videos v
		LEFT JOIN users u ON u.id = v.user_id
		WHERE 1=1
	`
	var args []interface{}

	videoID := r.URL.Query().Get("id")
	if videoID != "" {
		query += " AND v.id = ?"
		args = append(args, videoID)
	}

	claims := middleware.GetUserFromContext(r)
	isAdmin := claims != nil && claims.Role == models.RoleAdmin
	isOwnerQuery := claims != nil && creatorID != "" && creatorID == claims.UserID

	if creatorID != "" {
		query += " AND v.user_id = ?"
		args = append(args, creatorID)
		if isAdmin || isOwnerQuery {
			if statusFilter != "" && statusFilter != "all" {
				query += " AND v.status = ?"
				args = append(args, statusFilter)
			}
		} else {
			query += " AND v.status = 'approved'"
		}
	} else if isAdmin {
		if statusFilter != "" && statusFilter != "all" {
			query += " AND v.status = ?"
			args = append(args, statusFilter)
		}
	} else {
		// Guests and non-admin callers can only see approved videos publicly.
		query += " AND v.status = 'approved'"
	}

	if cat != "" && strings.ToLower(cat) != "all" {
		query += " AND v.category = ?"
		args = append(args, strings.ToLower(cat))
	}

	videoType := r.URL.Query().Get("video_type")
	if videoType != "" && videoType != "all" {
		query += " AND (v.video_type = ? OR (v.video_type IS NULL AND ? = 'landscape'))"
		args = append(args, videoType, videoType)
	}

	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if search == "" {
		search = strings.TrimSpace(r.URL.Query().Get("q"))
	}
	if search != "" {
		query += " AND (v.title LIKE ? OR v.description LIKE ? OR v.creator_name LIKE ?)"
		pattern := "%" + search + "%"
		args = append(args, pattern, pattern, pattern)
	}

	query += " ORDER BY v.created_at DESC"

	likedSet := map[string]bool{}
	if claims := middleware.GetUserFromContext(r); claims != nil && claims.UserID != "" {
		if lRows, lErr := database.DB.QueryContext(r.Context(), "SELECT video_id FROM video_likes WHERE user_id = ?", claims.UserID); lErr == nil {
			for lRows.Next() {
				var vid string
				if err := lRows.Scan(&vid); err == nil {
					likedSet[vid] = true
				}
			}
			lRows.Close()
		}
	}

	rows, err := database.DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	baseURL := playback.GetPublicAPIBaseURL(r)
	var videos []models.Video
	for rows.Next() {
		var v models.Video
		if err := rows.Scan(
			&v.ID, &v.UserID, &v.CreatorName, &v.ChannelName, &v.ChannelLogo,
			&v.CreatorTier, &v.Title, &v.Description, &v.Category, &v.VideoType,
			&v.DurationMinutes, &v.VideoURL, &v.HLSURL, &v.ThumbnailURL, &v.Status, &v.TranscodeStatus,
			&v.ViewsCount, &v.LikesCount, &v.SharesCount, &v.CommentsCount, &v.TotalWatchMins,
			&v.TotalEarned, &v.CreatedAt, &v.UpdatedAt,
		); err == nil {
			v.IsLiked = likedSet[v.ID]
			if v.TranscodeStatus == "ready" || v.HLSURL != "" {
				token, _ := playback.GeneratePlaybackToken(v.ID, 4*time.Hour)
				v.HLSURL = fmt.Sprintf("%s/api/playback/%s/master.m3u8?token=%s", baseURL, v.ID, token)
			}
			videos = append(videos, v)
		}
	}
	if videos == nil {
		videos = []models.Video{}
	}
	jsonResponse(w, http.StatusOK, videos)
}

func CreateVideo(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized: valid creator bearer token required"}`, http.StatusUnauthorized)
		return
	}

	var req struct {
		Title           string               `json:"title"`
		Description     string               `json:"description"`
		Category        models.VideoCategory `json:"category"`
		VideoType       string               `json:"video_type"`
		DurationMinutes float64              `json:"duration_minutes"`
		VideoURL        string               `json:"video_url"`
		ThumbnailURL    string               `json:"thumbnail_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json payload"}`, http.StatusBadRequest)
		return
	}

	title := strings.TrimSpace(req.Title)
	if len(title) < 3 || len(title) > 120 {
		http.Error(w, `{"error":"title must be between 3 and 120 characters"}`, http.StatusBadRequest)
		return
	}

	validCategories := map[models.VideoCategory]bool{
		models.CatSelf:      true,
		models.CatPromotion: true,
		models.CatProduct:   true,
		models.CatBusiness:  true,
	}
	var catExists int
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM categories WHERE slug = ? OR id = ?", req.Category, req.Category).Scan(&catExists)
	if !validCategories[req.Category] && catExists == 0 {
		http.Error(w, `{"error":"invalid category; does not exist on platform"}`, http.StatusBadRequest)
		return
	}

	if req.DurationMinutes < 1.0 || req.DurationMinutes > 180.0 {
		http.Error(w, `{"error":"duration must be between 1 and 180 minutes"}`, http.StatusBadRequest)
		return
	}

	videoURL := strings.TrimSpace(req.VideoURL)
	if videoURL == "" || (!strings.HasPrefix(videoURL, "http://") && !strings.HasPrefix(videoURL, "https://") && !strings.HasPrefix(videoURL, "blob:") && !strings.HasPrefix(videoURL, "data:")) {
		http.Error(w, `{"error":"valid video url (http/https/blob) is required"}`, http.StatusBadRequest)
		return
	}

	thumbnailURL := strings.TrimSpace(req.ThumbnailURL)
	if thumbnailURL != "" && (!strings.HasPrefix(thumbnailURL, "http://") && !strings.HasPrefix(thumbnailURL, "https://") && !strings.HasPrefix(thumbnailURL, "blob:") && !strings.HasPrefix(thumbnailURL, "data:")) {
		http.Error(w, `{"error":"thumbnail url must be a valid address"}`, http.StatusBadRequest)
		return
	}

	var creatorName string
	var creatorTier models.CreatorTier
	var isActive bool
	err := database.DB.QueryRowContext(r.Context(), "SELECT name, tier, is_active FROM users WHERE id = ?", claims.UserID).Scan(&creatorName, &creatorTier, &isActive)
	if err != nil || !isActive {
		http.Error(w, `{"error":"creator account is invalid or deactivated"}`, http.StatusForbidden)
		return
	}

	v := models.Video{
		ID:              randomID("vid"),
		UserID:          claims.UserID, // Secure: bound to authenticated claims
		CreatorName:     creatorName,
		CreatorTier:     creatorTier,
		Title:           title,
		Description:     strings.TrimSpace(req.Description),
		Category:        req.Category,
		VideoType:       req.VideoType,
		DurationMinutes: req.DurationMinutes,
		VideoURL:        videoURL,
		ThumbnailURL:    thumbnailURL,
		Status:          models.StatusPending,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	if v.VideoType == "" {
		if v.DurationMinutes <= 2.0 {
			v.VideoType = "short"
		} else {
			v.VideoType = "landscape"
		}
	}

	_, err = database.DB.ExecContext(r.Context(), `
		INSERT INTO videos 
			(id, user_id, creator_name, creator_tier, title, description, category, video_type, duration_minutes, video_url, thumbnail_url, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, v.ID, v.UserID, v.CreatorName, v.CreatorTier, v.Title, v.Description, v.Category, v.VideoType, v.DurationMinutes, v.VideoURL, v.ThumbnailURL, v.Status, v.CreatedAt, v.UpdatedAt)

	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"failed to save video: %v"}`, err), http.StatusInternalServerError)
		return
	}

	logger.LogAction(v.UserID, "video_uploaded", v.ID, fmt.Sprintf("Submitted for review [%s]", v.Category))
	jsonResponse(w, http.StatusCreated, map[string]interface{}{
		"status":  "submitted",
		"message": "Video uploaded successfully and submitted for Admin verification.",
		"video":   v,
	})
}

func LikeVideo(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	videoID := chi.URLParam(r, "id")
	var req struct {
		Unlike *bool `json:"unlike,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "database transaction error")
		return
	}
	defer tx.Rollback()

	var currentCount int64
	var videoStatus string
	if err := tx.QueryRowContext(r.Context(), "SELECT likes_count, COALESCE(status, '') FROM videos WHERE id = ?", videoID).Scan(&currentCount, &videoStatus); err != nil {
		jsonError(w, http.StatusNotFound, "video not found")
		return
	}
	if videoStatus != "approved" && claims.Role != models.RoleAdmin {
		jsonError(w, http.StatusForbidden, "cannot like an unapproved video")
		return
	}

	var existingID string
	alreadyLiked := tx.QueryRowContext(r.Context(), "SELECT id FROM video_likes WHERE video_id = ? AND user_id = ?", videoID, claims.UserID).Scan(&existingID) == nil

	wantLiked := !alreadyLiked
	if req.Unlike != nil {
		wantLiked = !(*req.Unlike)
	}

	finalLiked := alreadyLiked
	if wantLiked && !alreadyLiked {
		res, execErr := tx.ExecContext(r.Context(), "INSERT INTO video_likes (id, video_id, user_id, created_at) VALUES (?, ?, ?, ?)", randomID("lk"), videoID, claims.UserID, time.Now())
		if execErr == nil {
			if affected, _ := res.RowsAffected(); affected > 0 {
				if _, uErr := tx.ExecContext(r.Context(), "UPDATE videos SET likes_count = likes_count + 1 WHERE id = ?", videoID); uErr != nil {
					jsonError(w, http.StatusInternalServerError, "failed to update likes count")
					return
				}
				finalLiked = true
			}
		} else {
			// Concurrent duplicate insert: treat as already liked
			finalLiked = true
		}
	} else if !wantLiked && alreadyLiked {
		res, execErr := tx.ExecContext(r.Context(), "DELETE FROM video_likes WHERE video_id = ? AND user_id = ?", videoID, claims.UserID)
		if execErr == nil {
			if affected, _ := res.RowsAffected(); affected > 0 {
				if _, uErr := tx.ExecContext(r.Context(), "UPDATE videos SET likes_count = CASE WHEN likes_count > 0 THEN likes_count - 1 ELSE 0 END WHERE id = ?", videoID); uErr != nil {
					jsonError(w, http.StatusInternalServerError, "failed to update likes count")
					return
				}
				finalLiked = false
			}
		}
	}

	_ = tx.QueryRowContext(r.Context(), "SELECT likes_count FROM videos WHERE id = ?", videoID).Scan(&currentCount)

	if err := tx.Commit(); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to save like")
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":      "success",
		"action":      "like",
		"video_id":    videoID,
		"liked":       finalLiked,
		"likes_count": currentCount,
	})
}

func ShareVideo(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	res, err := database.DB.ExecContext(r.Context(), "UPDATE videos SET shares_count = shares_count + 1 WHERE id = ? AND status = 'approved'", videoID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to record share")
		return
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		jsonError(w, http.StatusNotFound, "video not found")
		return
	}
	var sharesCount int64
	_ = database.DB.QueryRowContext(r.Context(), "SELECT shares_count FROM videos WHERE id = ?", videoID).Scan(&sharesCount)
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":       "success",
		"action":       "share",
		"video_id":     videoID,
		"shares_count": sharesCount,
	})
}

func ListComments(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	rows, err := database.DB.QueryContext(r.Context(), `
		SELECT c.id, c.video_id, c.user_id, c.user_name, COALESCE(u.channel_logo, ''), c.content, c.created_at
		FROM video_comments c
		LEFT JOIN users u ON u.id = c.user_id
		WHERE c.video_id = ?
		ORDER BY c.created_at DESC
	`, videoID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var comments []models.VideoComment
	for rows.Next() {
		var c models.VideoComment
		if err := rows.Scan(&c.ID, &c.VideoID, &c.UserID, &c.UserName, &c.UserAvatar, &c.Content, &c.CreatedAt); err == nil {
			comments = append(comments, c)
		}
	}
	if comments == nil {
		comments = []models.VideoComment{}
	}
	jsonResponse(w, http.StatusOK, comments)
}

func CreateComment(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	videoID := chi.URLParam(r, "id")
	var req struct {
		UserName string `json:"user_name"`
		Content  string `json:"content"`
		Text     string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		content = strings.TrimSpace(req.Text)
	}
	if content == "" {
		jsonError(w, http.StatusBadRequest, "comment cannot be empty")
		return
	}
	if len(content) > 1000 {
		jsonError(w, http.StatusBadRequest, "comment must be under 1000 characters")
		return
	}

	var videoStatus string
	if err := database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(status, '') FROM videos WHERE id = ?", videoID).Scan(&videoStatus); err != nil {
		jsonError(w, http.StatusNotFound, "video not found")
		return
	}
	if videoStatus != "approved" && claims.Role != models.RoleAdmin {
		jsonError(w, http.StatusForbidden, "cannot comment on an unapproved video")
		return
	}

	userID := claims.UserID
	var userName, userAvatar string
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(name, ''), COALESCE(channel_logo, '') FROM users WHERE id = ?", userID).Scan(&userName, &userAvatar)
	if strings.TrimSpace(userName) == "" {
		userName = strings.TrimSpace(req.UserName)
	}
	if userName == "" {
		userName = "Community Creator"
	}

	commentID := randomID("cmt")
	now := time.Now()

	tx, txErr := database.DB.BeginTx(r.Context(), nil)
	if txErr != nil {
		jsonError(w, http.StatusInternalServerError, "failed to save comment")
		return
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO video_comments (id, video_id, user_id, user_name, content, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, commentID, videoID, userID, userName, content, now); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to save comment")
		return
	}
	if _, err := tx.ExecContext(r.Context(), "UPDATE videos SET comments_count = comments_count + 1 WHERE id = ?", videoID); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to update comments count")
		return
	}
	if err := tx.Commit(); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to commit comment")
		return
	}

	jsonResponse(w, http.StatusCreated, models.VideoComment{
		ID:         commentID,
		VideoID:    videoID,
		UserID:     userID,
		UserName:   userName,
		UserAvatar: userAvatar,
		Content:    content,
		CreatedAt:  now,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Dynamic Platform Settings (Admin Configurable Monetization Rules)
// ─────────────────────────────────────────────────────────────────────────────

func FetchPlatformSettings(ctx context.Context) models.PlatformSettings {
	settings := models.PlatformSettings{
		PayoutMode:       "fixed_per_video",
		FixedRateSilver:  50.00,
		FixedRateGold:    65.00,
		FixedRateDiamond: 85.00,
		Rate30m:          80.00,
		Rate20m:          60.00,
		Rate10m:          50.00,
		Rate5m:           35.00,
		Rate2m:           25.00,
		MilestoneSilver:  2500.00,
		MilestoneGold:    5000.00,
		MilestoneDiamond: 10000.00,
		BanAIVideos:      true,
	}

	rows, err := database.DB.QueryContext(ctx, "SELECT setting_key, setting_value FROM platform_settings")
	if err != nil {
		return settings
	}
	defer rows.Close()

	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			switch k {
			case "payout_mode":
				settings.PayoutMode = v
			case "fixed_rate_silver":
				_, _ = fmt.Sscanf(v, "%f", &settings.FixedRateSilver)
			case "fixed_rate_gold":
				_, _ = fmt.Sscanf(v, "%f", &settings.FixedRateGold)
			case "fixed_rate_diamond":
				_, _ = fmt.Sscanf(v, "%f", &settings.FixedRateDiamond)
			case "rate_30m":
				_, _ = fmt.Sscanf(v, "%f", &settings.Rate30m)
			case "rate_20m":
				_, _ = fmt.Sscanf(v, "%f", &settings.Rate20m)
			case "rate_10m":
				_, _ = fmt.Sscanf(v, "%f", &settings.Rate10m)
			case "rate_5m":
				_, _ = fmt.Sscanf(v, "%f", &settings.Rate5m)
			case "rate_2m":
				_, _ = fmt.Sscanf(v, "%f", &settings.Rate2m)
			case "milestone_silver":
				_, _ = fmt.Sscanf(v, "%f", &settings.MilestoneSilver)
			case "milestone_gold":
				_, _ = fmt.Sscanf(v, "%f", &settings.MilestoneGold)
			case "milestone_diamond":
				_, _ = fmt.Sscanf(v, "%f", &settings.MilestoneDiamond)
			case "ban_ai_videos":
				settings.BanAIVideos = (v == "true" || v == "1")
			}
		}
	}
	return settings
}

func GetPlatformSettings(w http.ResponseWriter, r *http.Request) {
	settings := FetchPlatformSettings(r.Context())
	jsonResponse(w, http.StatusOK, settings)
}

func UpdatePlatformSettings(w http.ResponseWriter, r *http.Request) {
	var req models.PlatformSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}

	now := time.Now()
	saveSetting := func(k, v string) {
		if database.DriverName == "mysql" {
			_, _ = database.DB.ExecContext(r.Context(), `
				INSERT INTO platform_settings (setting_key, setting_value, updated_at)
				VALUES (?, ?, ?)
				ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value), updated_at = VALUES(updated_at)
			`, k, v, now)
		} else {
			_, _ = database.DB.ExecContext(r.Context(), `
				INSERT OR REPLACE INTO platform_settings (setting_key, setting_value, updated_at)
				VALUES (?, ?, ?)
			`, k, v, now)
		}
	}

	saveSetting("payout_mode", req.PayoutMode)
	saveSetting("fixed_rate_silver", fmt.Sprintf("%.2f", req.FixedRateSilver))
	saveSetting("fixed_rate_gold", fmt.Sprintf("%.2f", req.FixedRateGold))
	saveSetting("fixed_rate_diamond", fmt.Sprintf("%.2f", req.FixedRateDiamond))
	saveSetting("rate_30m", fmt.Sprintf("%.2f", req.Rate30m))
	saveSetting("rate_20m", fmt.Sprintf("%.2f", req.Rate20m))
	saveSetting("rate_10m", fmt.Sprintf("%.2f", req.Rate10m))
	saveSetting("rate_5m", fmt.Sprintf("%.2f", req.Rate5m))
	saveSetting("rate_2m", fmt.Sprintf("%.2f", req.Rate2m))
	saveSetting("milestone_silver", fmt.Sprintf("%.2f", req.MilestoneSilver))
	saveSetting("milestone_gold", fmt.Sprintf("%.2f", req.MilestoneGold))
	saveSetting("milestone_diamond", fmt.Sprintf("%.2f", req.MilestoneDiamond))
	aiVal := "false"
	if req.BanAIVideos {
		aiVal = "true"
	}
	saveSetting("ban_ai_videos", aiVal)

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "update_platform_settings", "settings", fmt.Sprintf("Mode: %s, SilverRate: ₹%.2f, BanAI: %v", req.PayoutMode, req.FixedRateSilver, req.BanAIVideos))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":   "success",
		"message":  "Monetization rules and payout settings updated successfully.",
		"settings": req,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Video & Interaction Handlers
// ─────────────────────────────────────────────────────────────────────────────

func ViewVideo(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	var req struct {
		UserID      string  `json:"user_id"`
		WatchedMins float64 `json:"watched_mins"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	watchMins := req.WatchedMins
	if watchMins <= 0 {
		watchMins = 1.0
	} else if watchMins > 240.0 {
		watchMins = 240.0
	}

	// Engagement tracking only (monetization is upload-approval based, not views)
	res, err := database.DB.ExecContext(r.Context(), `
		UPDATE videos 
		SET views_count = views_count + 1, total_watch_mins = total_watch_mins + ?
		WHERE id = ? AND status = 'approved'
	`, watchMins, videoID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to record view")
		return
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		jsonError(w, http.StatusNotFound, "video not found")
		return
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status": "success",
		"action": "view",
	})
}

// getBaseDurationRate calculates per-view earning rate from duration bucket:
// 30m: ₹25.00 (from 1500/60)
// 20m: ₹16.67 (from 1000/60)
// 10m: ₹8.33  (from 500/60)
// 5m:  ₹4.17  (from 250/60)
// 2m:  ₹1.67  (from 100/60)
func getBaseDurationRate(mins float64) float64 {
	switch {
	case mins >= 30.0:
		return 25.00
	case mins >= 20.0:
		return 16.67
	case mins >= 10.0:
		return 8.33
	case mins >= 5.0:
		return 4.17
	default:
		return 1.67
	}
}

func getTierCap(tier models.CreatorTier) float64 {
	switch tier {
	case models.TierDiamond:
		return 10000.0
	case models.TierGold:
		return 5000.0
	default:
		return 2500.0
	}
}

// CalculateCreatorEligibility evaluates the creator's approved video count across
// all 5 duration buckets (30m, 20m, 10m, 5m, 2m).
// Silver eligibility requires 10 approved videos in each bucket (total 50).
// Gold eligibility requires 25 approved videos in each bucket (total 125).
// Diamond eligibility requires 50 approved videos in each bucket (total 250).
func CalculateCreatorEligibility(ctx context.Context, userID string) (*models.CreatorEligibility, error) {
	var currentTier models.CreatorTier
	var totalEarned float64
	err := database.DB.QueryRowContext(ctx, "SELECT tier FROM users WHERE id = ?", userID).Scan(&currentTier)
	if err != nil {
		return nil, err
	}

	_ = database.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(total_earned), 0) FROM videos WHERE user_id = ?", userID).Scan(&totalEarned)

	// Fetch approved video durations for this creator (close cursor before follow-up SQLite writes/reads)
	rows, err := database.DB.QueryContext(ctx, "SELECT duration_minutes FROM videos WHERE user_id = ? AND status = 'approved'", userID)
	if err != nil {
		return nil, err
	}

	var count30, count20, count10, count5, count2 int
	var totalApproved int
	for rows.Next() {
		var d float64
		if err := rows.Scan(&d); err == nil {
			totalApproved++
			switch {
			case d >= 30.0:
				count30++
			case d >= 20.0:
				count20++
			case d >= 10.0:
				count10++
			case d >= 5.0:
				count5++
			default:
				count2++
			}
		}
	}
	rows.Close()

	// Check eligibility thresholds
	isSilver := count30 >= 10 && count20 >= 10 && count10 >= 10 && count5 >= 10 && count2 >= 10
	isGold := count30 >= 25 && count20 >= 25 && count10 >= 25 && count5 >= 25 && count2 >= 25
	isDiamond := count30 >= 50 && count20 >= 50 && count10 >= 50 && count5 >= 50 && count2 >= 50

	var effectiveTier models.CreatorTier
	var isMonetized bool
	var tierCap float64
	var nextTier models.CreatorTier
	var targetCount int
	var nextTarget int
	var statusMsg string

	if isDiamond {
		effectiveTier = models.TierDiamond
		isMonetized = true
		tierCap = 10000.0
		targetCount = 50
		statusMsg = "Diamond Tier Unlocked! Maximum monetization earning capacity is ₹10,000."
	} else if isGold {
		effectiveTier = models.TierGold
		isMonetized = true
		tierCap = 5000.0
		targetCount = 25
		nextTier = models.TierDiamond
		nextTarget = 50
		statusMsg = "Gold Tier Unlocked! Earn up to ₹5,000. Upload 50 videos in each duration bucket to reach Diamond Tier (₹10,000 cap)."
	} else if isSilver {
		effectiveTier = models.TierSilver
		isMonetized = true
		tierCap = 2500.0
		targetCount = 10
		nextTier = models.TierGold
		nextTarget = 25
		statusMsg = "Silver Tier Unlocked! Earn up to ₹2,500. Upload 25 videos in each duration bucket to reach Gold Tier (₹5,000 cap)."
	} else {
		effectiveTier = models.TierSilver
		isMonetized = false
		tierCap = 2500.0
		targetCount = 10
		statusMsg = "Monetization Locked: You must upload at least 10 approved videos in each duration category (30m, 20m, 10m, 5m, 2m) to unlock Silver monetization."
	}

	// Synchronize user tier in database only on upgrade (never downgrade manually promoted tiers).
	tierRank := func(t models.CreatorTier) int {
		switch t {
		case models.TierDiamond:
			return 3
		case models.TierGold:
			return 2
		default:
			return 1
		}
	}
	if tierRank(effectiveTier) > tierRank(currentTier) {
		_, _ = database.DB.ExecContext(ctx, "UPDATE users SET tier = ? WHERE id = ?", effectiveTier, userID)
	} else if tierRank(currentTier) > tierRank(effectiveTier) {
		effectiveTier = currentTier
	}

	settings := FetchPlatformSettings(ctx)
	r30, r20, r10, r5, r2 := settings.FixedRateSilver, settings.FixedRateSilver, settings.FixedRateSilver, settings.FixedRateSilver, settings.FixedRateSilver
	if effectiveTier == models.TierGold {
		r30, r20, r10, r5, r2 = settings.FixedRateGold, settings.FixedRateGold, settings.FixedRateGold, settings.FixedRateGold, settings.FixedRateGold
	} else if effectiveTier == models.TierDiamond {
		r30, r20, r10, r5, r2 = settings.FixedRateDiamond, settings.FixedRateDiamond, settings.FixedRateDiamond, settings.FixedRateDiamond, settings.FixedRateDiamond
	}
	if settings.PayoutMode == "duration_weighted" {
		r30, r20, r10, r5, r2 = settings.Rate30m, settings.Rate20m, settings.Rate10m, settings.Rate5m, settings.Rate2m
	}

	buckets := []models.DurationBucketQuota{
		{Key: "30m", Label: "30 Minutes Videos", MinMinutes: 30, ApprovedCount: count30, TargetCount: targetCount, Completed: count30 >= targetCount, RatePerView: r30},
		{Key: "20m", Label: "20 Minutes Videos", MinMinutes: 20, ApprovedCount: count20, TargetCount: targetCount, Completed: count20 >= targetCount, RatePerView: r20},
		{Key: "10m", Label: "10 Minutes Videos", MinMinutes: 10, ApprovedCount: count10, TargetCount: targetCount, Completed: count10 >= targetCount, RatePerView: r10},
		{Key: "5m",  Label: "5 Minutes Videos",  MinMinutes: 5,  ApprovedCount: count5,  TargetCount: targetCount, Completed: count5 >= targetCount,  RatePerView: r5},
		{Key: "2m",  Label: "2 Minutes Videos",  MinMinutes: 2,  ApprovedCount: count2,  TargetCount: targetCount, Completed: count2 >= targetCount,  RatePerView: r2},
	}

	return &models.CreatorEligibility{
		UserID:        userID,
		CurrentTier:   effectiveTier,
		IsMonetized:   isMonetized,
		TotalEarned:   totalEarned,
		TierCap:       tierCap,
		TotalVideos:   totalApproved,
		Buckets:       buckets,
		StatusMessage: statusMsg,
		NextTier:      nextTier,
		NextTarget:    nextTarget,
	}, nil
}

// GetCreatorEligibility HTTP handler (owner or admin only)
func GetCreatorEligibility(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	targetUserID := strings.TrimSpace(chi.URLParam(r, "id"))
	if targetUserID == "" {
		targetUserID = strings.TrimSpace(r.URL.Query().Get("user_id"))
	}
	if targetUserID == "" || targetUserID == "me" {
		targetUserID = claims.UserID
	}
	if targetUserID != claims.UserID && claims.Role != models.RoleAdmin {
		jsonError(w, http.StatusForbidden, "forbidden: cannot view another creator's eligibility")
		return
	}

	eligibility, err := CalculateCreatorEligibility(r.Context(), targetUserID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to compute eligibility")
		return
	}

	jsonResponse(w, http.StatusOK, eligibility)
}

// ─────────────────────────────────────────────────────────────────────────────
// Admin Moderation Handlers
// ─────────────────────────────────────────────────────────────────────────────

type AdminVideoItem struct {
	models.Video
	CreatorEmail  string `json:"creator_email,omitempty"`
	AccountStatus string `json:"account_status,omitempty"`
	IsKYCVerified bool   `json:"is_kyc_verified"`
}

func AdminListVideos(w http.ResponseWriter, r *http.Request) {
	rows, err := database.DB.QueryContext(r.Context(), `
		SELECT v.id, v.user_id, v.creator_name, v.creator_tier, v.title, COALESCE(v.description, ''),
		       v.category, COALESCE(v.video_type, 'landscape'), v.duration_minutes,
		       COALESCE(v.video_url, ''), COALESCE(v.hls_url, ''), COALESCE(v.thumbnail_url, ''),
		       v.status, COALESCE(v.transcode_status, 'ready'), COALESCE(v.reject_reason, ''),
		       v.views_count, v.likes_count, v.shares_count, v.comments_count,
		       v.total_watch_mins, v.total_earned, v.created_at, v.updated_at,
		       COALESCE(NULLIF(u.channel_name, ''), NULLIF(u.name, ''), v.creator_name),
		       COALESCE(u.channel_logo, ''),
		       COALESCE(u.email, ''),
		       COALESCE(u.account_status, 'active'),
		       COALESCE(k.is_verified, 0)
		FROM videos v
		LEFT JOIN users u ON u.id = v.user_id
		LEFT JOIN user_kyc k ON k.user_id = v.user_id
		ORDER BY v.created_at DESC
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	baseURL := playback.GetPublicAPIBaseURL(r)
	var videos []AdminVideoItem
	for rows.Next() {
		var item AdminVideoItem
		var kycVerified int
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.CreatorName, &item.CreatorTier, &item.Title, &item.Description,
			&item.Category, &item.VideoType, &item.DurationMinutes,
			&item.VideoURL, &item.HLSURL, &item.ThumbnailURL,
			&item.Status, &item.TranscodeStatus, &item.RejectReason,
			&item.ViewsCount, &item.LikesCount, &item.SharesCount, &item.CommentsCount,
			&item.TotalWatchMins, &item.TotalEarned, &item.CreatedAt, &item.UpdatedAt,
			&item.ChannelName, &item.ChannelLogo, &item.CreatorEmail, &item.AccountStatus, &kycVerified,
		); err == nil {
			item.IsKYCVerified = kycVerified == 1
			if item.TranscodeStatus == "ready" || item.HLSURL != "" {
				token, _ := playback.GeneratePlaybackToken(item.ID, 4*time.Hour)
				item.HLSURL = fmt.Sprintf("%s/api/playback/%s/master.m3u8?token=%s", baseURL, item.ID, token)
			}
			videos = append(videos, item)
		}
	}
	if videos == nil {
		videos = []AdminVideoItem{}
	}
	jsonResponse(w, http.StatusOK, videos)
}

// EvaluateAndAwardSilverReward checks if the creator has completed the required video quota
// across all 5 duration buckets (10 videos in each bucket = 50 total).
// If Silver quota is achieved, AND bank KYC is verified (is_verified = 1),
// AND the reward has not been paid yet, it atomically disburses the Silver Tier Milestone Reward.
func EvaluateAndAwardSilverReward(ctx context.Context, userID string) (awarded bool, amount float64, statusMsg string, err error) {
	// 1. Check if user already claimed silver reward
	var alreadyPaid int
	err = database.DB.QueryRowContext(ctx, "SELECT COALESCE(silver_reward_paid, 0) FROM users WHERE id = ?", userID).Scan(&alreadyPaid)
	if err != nil {
		return false, 0, "user not found", err
	}
	if alreadyPaid == 1 {
		return false, 0, "Silver tier milestone reward already disbursed", nil
	}

	// 2. Count approved videos in each of the 5 duration buckets (close cursor before follow-up SQLite queries)
	rows, err := database.DB.QueryContext(ctx, "SELECT duration_minutes FROM videos WHERE user_id = ? AND status = 'approved'", userID)
	if err != nil {
		return false, 0, "failed to query videos", err
	}

	var count30, count20, count10, count5, count2 int
	for rows.Next() {
		var d float64
		if err := rows.Scan(&d); err == nil {
			switch {
			case d >= 30.0:
				count30++
			case d >= 20.0:
				count20++
			case d >= 10.0:
				count10++
			case d >= 5.0:
				count5++
			default:
				count2++
			}
		}
	}
	rows.Close()

	// Threshold: 10 approved videos in each of the 5 duration buckets (total 50)
	targetPerBucket := 10
	quotaCompleted := count30 >= targetPerBucket && count20 >= targetPerBucket && count10 >= targetPerBucket && count5 >= targetPerBucket && count2 >= targetPerBucket
	if !quotaCompleted {
		totalApproved := count30 + count20 + count10 + count5 + count2
		return false, 0, fmt.Sprintf("Quota in progress (%d/50 videos completed across duration buckets)", totalApproved), nil
	}

	// 3. Quota reached! Now check if KYC is completed and verified
	var kycVerified int
	_ = database.DB.QueryRowContext(ctx, "SELECT COALESCE(is_verified, 0) FROM user_kyc WHERE user_id = ?", userID).Scan(&kycVerified)
	if kycVerified != 1 {
		return false, 0, "Silver quota achieved (50/50 videos)! Reward on hold pending Bank KYC verification.", nil
	}

	// 4. Both Quota and Verified KYC conditions met! Atomically disburse milestone reward once.
	settings := FetchPlatformSettings(ctx)
	rewardAmount := 2500.0
	if settings.MilestoneSilver > 0 {
		rewardAmount = settings.MilestoneSilver
	}

	tx, txErr := database.DB.BeginTx(ctx, nil)
	if txErr != nil {
		return false, 0, "transaction error", txErr
	}
	defer tx.Rollback()

	now := time.Now()
	res, err := tx.ExecContext(ctx, `
		UPDATE users
		SET wallet_amount = wallet_amount + ?, silver_reward_paid = 1, silver_reward_paid_at = ?, tier = 'silver'
		WHERE id = ? AND COALESCE(silver_reward_paid, 0) = 0
	`, rewardAmount, now, userID)
	if err != nil {
		return false, 0, "failed to update user wallet", err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return false, 0, "Silver tier milestone reward already disbursed", nil
	}

	var newBalance float64
	if err := tx.QueryRowContext(ctx, "SELECT wallet_amount FROM users WHERE id = ?", userID).Scan(&newBalance); err != nil {
		return false, 0, "failed to read updated wallet balance", err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO wallet_transactions (id, user_id, amount, type, description, balance_after, created_at)
		VALUES (?, ?, ?, 'credit_tier_milestone_silver', 'Silver Tier Milestone Reward: 50 Approved Videos + Verified Bank KYC', ?, ?)
	`, randomID("tx"), userID, rewardAmount, newBalance, now)
	if err != nil {
		return false, 0, "failed to record transaction", err
	}

	if commitErr := tx.Commit(); commitErr != nil {
		return false, 0, "failed to commit reward", commitErr
	}

	logger.LogAction("system", "silver_tier_reward_awarded", userID, fmt.Sprintf("Awarded ₹%.2f Silver Tier Milestone payout to user %s", rewardAmount, userID))
	return true, rewardAmount, fmt.Sprintf("Silver Tier Milestone Reward of ₹%.2f successfully credited!", rewardAmount), nil
}

// EvaluateAndAwardGoldReward checks if the creator has unlocked Gold Tier (25 approved videos in each of the 5 duration buckets = 125 total)
// AND has verified Bank KYC, and atomically disburses the Gold Tier Milestone Reward (default ₹5,000.00).
func EvaluateAndAwardGoldReward(ctx context.Context, userID string) (awarded bool, amount float64, statusMsg string, err error) {
	var silverPaid, goldPaid int
	err = database.DB.QueryRowContext(ctx, "SELECT COALESCE(silver_reward_paid, 0), COALESCE(gold_reward_paid, 0) FROM users WHERE id = ?", userID).Scan(&silverPaid, &goldPaid)
	if err != nil {
		return false, 0, "user not found", err
	}
	if goldPaid == 1 {
		return false, 0, "Gold tier milestone reward already disbursed", nil
	}
	if silverPaid != 1 {
		return false, 0, "Must complete Silver tier before qualifying for Gold", nil
	}

	rows, err := database.DB.QueryContext(ctx, "SELECT duration_minutes FROM videos WHERE user_id = ? AND status = 'approved'", userID)
	if err != nil {
		return false, 0, "failed to query videos", err
	}

	var count30, count20, count10, count5, count2 int
	for rows.Next() {
		var d float64
		if err := rows.Scan(&d); err == nil {
			switch {
			case d >= 30.0:
				count30++
			case d >= 20.0:
				count20++
			case d >= 10.0:
				count10++
			case d >= 5.0:
				count5++
			default:
				count2++
			}
		}
	}
	rows.Close()

	targetPerBucket := 25
	quotaCompleted := count30 >= targetPerBucket && count20 >= targetPerBucket && count10 >= targetPerBucket && count5 >= targetPerBucket && count2 >= targetPerBucket
	if !quotaCompleted {
		totalApproved := count30 + count20 + count10 + count5 + count2
		return false, 0, fmt.Sprintf("Gold quota in progress (%d/125 videos completed across duration buckets)", totalApproved), nil
	}

	var kycVerified int
	_ = database.DB.QueryRowContext(ctx, "SELECT COALESCE(is_verified, 0) FROM user_kyc WHERE user_id = ?", userID).Scan(&kycVerified)
	if kycVerified != 1 {
		return false, 0, "Gold quota achieved (125/125 videos)! Reward on hold pending Bank KYC verification.", nil
	}

	settings := FetchPlatformSettings(ctx)
	rewardAmount := 5000.0
	if settings.MilestoneGold > 0 {
		rewardAmount = settings.MilestoneGold
	}

	tx, txErr := database.DB.BeginTx(ctx, nil)
	if txErr != nil {
		return false, 0, "transaction error", txErr
	}
	defer tx.Rollback()

	now := time.Now()
	res, err := tx.ExecContext(ctx, `
		UPDATE users
		SET wallet_amount = wallet_amount + ?, gold_reward_paid = 1, gold_reward_paid_at = ?, tier = 'gold'
		WHERE id = ? AND COALESCE(silver_reward_paid, 0) = 1 AND COALESCE(gold_reward_paid, 0) = 0
	`, rewardAmount, now, userID)
	if err != nil {
		return false, 0, "failed to update user wallet", err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return false, 0, "Gold tier milestone reward already disbursed", nil
	}

	var newBalance float64
	if err := tx.QueryRowContext(ctx, "SELECT wallet_amount FROM users WHERE id = ?", userID).Scan(&newBalance); err != nil {
		return false, 0, "failed to read updated wallet balance", err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO wallet_transactions (id, user_id, amount, type, description, balance_after, created_at)
		VALUES (?, ?, ?, 'credit_tier_milestone_gold', 'Gold Tier Milestone Reward: 125 Approved Videos + Verified Bank KYC', ?, ?)
	`, randomID("tx"), userID, rewardAmount, newBalance, now)
	if err != nil {
		return false, 0, "failed to record transaction", err
	}

	if commitErr := tx.Commit(); commitErr != nil {
		return false, 0, "failed to commit reward", commitErr
	}

	logger.LogAction("system", "gold_tier_reward_awarded", userID, fmt.Sprintf("Awarded ₹%.2f Gold Tier Milestone payout to user %s", rewardAmount, userID))
	return true, rewardAmount, fmt.Sprintf("Gold Tier Milestone Reward of ₹%.2f successfully credited!", rewardAmount), nil
}

// EvaluateAndAwardDiamondReward checks if the creator has unlocked Diamond Tier (50 approved videos in each of the 5 duration buckets = 250 total)
// AND has verified Bank KYC, and atomically disburses the Diamond Tier Milestone Reward (default ₹10,000.00).
func EvaluateAndAwardDiamondReward(ctx context.Context, userID string) (awarded bool, amount float64, statusMsg string, err error) {
	var goldPaid, diamondPaid int
	err = database.DB.QueryRowContext(ctx, "SELECT COALESCE(gold_reward_paid, 0), COALESCE(diamond_reward_paid, 0) FROM users WHERE id = ?", userID).Scan(&goldPaid, &diamondPaid)
	if err != nil {
		return false, 0, "user not found", err
	}
	if diamondPaid == 1 {
		return false, 0, "Diamond tier milestone reward already disbursed", nil
	}
	if goldPaid != 1 {
		return false, 0, "Must complete Gold tier before qualifying for Diamond", nil
	}

	rows, err := database.DB.QueryContext(ctx, "SELECT duration_minutes FROM videos WHERE user_id = ? AND status = 'approved'", userID)
	if err != nil {
		return false, 0, "failed to query videos", err
	}

	var count30, count20, count10, count5, count2 int
	for rows.Next() {
		var d float64
		if err := rows.Scan(&d); err == nil {
			switch {
			case d >= 30.0:
				count30++
			case d >= 20.0:
				count20++
			case d >= 10.0:
				count10++
			case d >= 5.0:
				count5++
			default:
				count2++
			}
		}
	}
	rows.Close()

	targetPerBucket := 50
	quotaCompleted := count30 >= targetPerBucket && count20 >= targetPerBucket && count10 >= targetPerBucket && count5 >= targetPerBucket && count2 >= targetPerBucket
	if !quotaCompleted {
		totalApproved := count30 + count20 + count10 + count5 + count2
		return false, 0, fmt.Sprintf("Diamond quota in progress (%d/250 videos completed across duration buckets)", totalApproved), nil
	}

	var kycVerified int
	_ = database.DB.QueryRowContext(ctx, "SELECT COALESCE(is_verified, 0) FROM user_kyc WHERE user_id = ?", userID).Scan(&kycVerified)
	if kycVerified != 1 {
		return false, 0, "Diamond quota achieved (250/250 videos)! Reward on hold pending Bank KYC verification.", nil
	}

	settings := FetchPlatformSettings(ctx)
	rewardAmount := 10000.0
	if settings.MilestoneDiamond > 0 {
		rewardAmount = settings.MilestoneDiamond
	}

	tx, txErr := database.DB.BeginTx(ctx, nil)
	if txErr != nil {
		return false, 0, "transaction error", txErr
	}
	defer tx.Rollback()

	now := time.Now()
	res, err := tx.ExecContext(ctx, `
		UPDATE users
		SET wallet_amount = wallet_amount + ?, diamond_reward_paid = 1, diamond_reward_paid_at = ?, tier = 'diamond'
		WHERE id = ? AND COALESCE(gold_reward_paid, 0) = 1 AND COALESCE(diamond_reward_paid, 0) = 0
	`, rewardAmount, now, userID)
	if err != nil {
		return false, 0, "failed to update user wallet", err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return false, 0, "Diamond tier milestone reward already disbursed", nil
	}

	var newBalance float64
	if err := tx.QueryRowContext(ctx, "SELECT wallet_amount FROM users WHERE id = ?", userID).Scan(&newBalance); err != nil {
		return false, 0, "failed to read updated wallet balance", err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO wallet_transactions (id, user_id, amount, type, description, balance_after, created_at)
		VALUES (?, ?, ?, 'credit_tier_milestone_diamond', 'Diamond Tier Milestone Reward: 250 Approved Videos + Verified Bank KYC', ?, ?)
	`, randomID("tx"), userID, rewardAmount, newBalance, now)
	if err != nil {
		return false, 0, "failed to record transaction", err
	}

	if commitErr := tx.Commit(); commitErr != nil {
		return false, 0, "failed to commit reward", commitErr
	}

	logger.LogAction("system", "diamond_tier_reward_awarded", userID, fmt.Sprintf("Awarded ₹%.2f Diamond Tier Milestone payout to user %s", rewardAmount, userID))
	return true, rewardAmount, fmt.Sprintf("Diamond Tier Milestone Reward of ₹%.2f successfully credited!", rewardAmount), nil
}

func AdminVerifyVideo(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	var req struct {
		Action string `json:"action"` // "approve" or "reject"
		Reason string `json:"reason,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var currentStatus, creatorID, title, tier, thumbURL string
	var durationMins, currentEarned float64
	err := database.DB.QueryRowContext(r.Context(), `
		SELECT status, user_id, title, creator_tier, duration_minutes, total_earned, COALESCE(thumbnail_url, '') 
		FROM videos WHERE id = ?
	`, videoID).Scan(&currentStatus, &creatorID, &title, &tier, &durationMins, &currentEarned, &thumbURL)

	if err != nil {
		http.Error(w, `{"error":"video not found"}`, http.StatusNotFound)
		return
	}

	var newStatus models.VideoStatus
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "approve":
		newStatus = models.StatusApproved
	case "reject":
		newStatus = models.StatusRejected
	case "pending", "reset":
		newStatus = models.StatusPending
	default:
		jsonError(w, http.StatusBadRequest, "invalid action: must be approve, reject, pending, or reset")
		return
	}

	// In the pure tier-based monetization model, individual video approvals do NOT credit per-video rewards.
	// Payouts are awarded exclusively when reaching tier milestones with verified KYC.
	payoutAmount := 0.0

	_, err = database.DB.ExecContext(r.Context(), "UPDATE videos SET status = ?, reject_reason = ?, updated_at = ? WHERE id = ?", newStatus, req.Reason, time.Now(), videoID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var milestoneMsg string
	var milestoneAwarded bool
	var milestoneAmount float64

	// If approved, evaluate if the creator has unlocked Silver, Gold, or Diamond milestone rewards
	if req.Action == "approve" {
		milestoneAwarded, milestoneAmount, milestoneMsg, _ = EvaluateAndAwardSilverReward(r.Context(), creatorID)
		if !milestoneAwarded {
			milestoneAwarded, milestoneAmount, milestoneMsg, _ = EvaluateAndAwardGoldReward(r.Context(), creatorID)
		}
		if !milestoneAwarded {
			milestoneAwarded, milestoneAmount, milestoneMsg, _ = EvaluateAndAwardDiamondReward(r.Context(), creatorID)
		}
	}

	// Trigger Push Notifications
	if PushSvc != nil {
		if req.Action == "approve" {
			// 1. Notify Creator of Approval
			PushSvc.NotifyUser(creatorID, push.Payload{
				Title:    "✅ Video Approved & Live!",
				Body:     fmt.Sprintf("Congratulations! '%s' was approved and is now public.", title),
				ImageURL: thumbURL,
				Data: map[string]string{
					"screen": "studio_video",
					"id":     videoID,
				},
			})

			// 2. Notify Channel Subscribers
			var channelName string
			_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(channel_name, name) FROM users WHERE id = ?", creatorID).Scan(&channelName)
			if channelName == "" {
				channelName = "Creator"
			}
			PushSvc.NotifyChannelSubscribers(creatorID, push.Payload{
				Title:    fmt.Sprintf("🔔 New Video from %s", channelName),
				Body:     fmt.Sprintf("'%s' is now streaming!", title),
				ImageURL: thumbURL,
				Data: map[string]string{
					"screen": "video",
					"id":     videoID,
				},
			}, "video:"+videoID)
		} else if req.Action == "reject" {
			// Notify Creator of Rejection with reason
			reason := strings.TrimSpace(req.Reason)
			if reason == "" {
				reason = "Does not meet community guidelines."
			}
			PushSvc.NotifyUser(creatorID, push.Payload{
				Title:    "⚠️ Video Review Update",
				Body:     fmt.Sprintf("'%s' was not approved. Reason: %s", title, reason),
				ImageURL: thumbURL,
				Data: map[string]string{
					"screen": "studio_video",
					"id":     videoID,
				},
			})
		}
	}

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_verify_video", videoID, fmt.Sprintf("Action: %s, MilestoneAwarded: %v (₹%.2f)", req.Action, milestoneAwarded, milestoneAmount))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":            "success",
		"video_id":          videoID,
		"new_status":        newStatus,
		"payout_credited":   payoutAmount,
		"milestone_awarded": milestoneAwarded,
		"milestone_amount":  milestoneAmount,
		"message":           milestoneMsg,
	})
}

func AdminDeleteVideo(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	var thumbURL string
	if err := database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(thumbnail_url, '') FROM videos WHERE id = ?", videoID).Scan(&thumbURL); err != nil {
		jsonError(w, http.StatusNotFound, "video not found")
		return
	}
	res, err := database.DB.ExecContext(r.Context(), "DELETE FROM videos WHERE id = ?", videoID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to delete video")
		return
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		jsonError(w, http.StatusNotFound, "video not found")
		return
	}
	_, _ = database.DB.ExecContext(r.Context(), "DELETE FROM video_likes WHERE video_id = ?", videoID)
	_, _ = database.DB.ExecContext(r.Context(), "DELETE FROM video_comments WHERE video_id = ?", videoID)
	cleanupVideoMedia(videoID, thumbURL)

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_delete_video", videoID, "Video permanently deleted by admin")

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "deleted",
		"message": fmt.Sprintf("Video %s deleted", videoID),
	})
}

func AdminToggleUserActive(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	var req struct {
		IsActive bool `json:"is_active"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	activeVal := 0
	accountStatus := "suspended"
	if req.IsActive {
		activeVal = 1
		accountStatus = "active"
	}

	_, err := database.DB.ExecContext(r.Context(), "UPDATE users SET is_active = ?, account_status = ? WHERE id = ?", activeVal, accountStatus, userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_toggle_user_active", userID, fmt.Sprintf("Active: %v", req.IsActive))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":         "success",
		"user_id":        userID,
		"is_active":      req.IsActive,
		"account_status": accountStatus,
	})
}

func AdminUpdateUserRole(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	var req struct {
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Role != "admin" && req.Role != "user" {
		http.Error(w, "invalid role: must be 'admin' or 'user'", http.StatusBadRequest)
		return
	}

	res, err := database.DB.ExecContext(r.Context(), "UPDATE users SET role = ?, updated_at = ? WHERE id = ?", req.Role, time.Now(), userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_update_user_role", userID, fmt.Sprintf("Role changed to: %s", req.Role))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "success",
		"user_id": userID,
		"role":    req.Role,
	})
}

// AdminDeleteUser permanently deletes a user account and cascades all associated records.
func AdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	adminClaims := middleware.GetUserFromContext(r)
	if adminClaims != nil && adminClaims.UserID == userID {
		jsonError(w, http.StatusBadRequest, "administrators cannot delete their own account")
		return
	}

	var exists int
	if err := database.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users WHERE id = ?", userID).Scan(&exists); err != nil || exists == 0 {
		jsonError(w, http.StatusNotFound, "user not found")
		return
	}

	if err := purgeUserRecords(r.Context(), userID); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to delete user account")
		return
	}

	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_delete_user", userID, "User permanently deleted by administrator")

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "deleted",
		"user_id": userID,
	})
}

// AdminBlockUser temporarily suspends a user with a violation reason.
func AdminBlockUser(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	adminClaims := middleware.GetUserFromContext(r)
	if adminClaims != nil && adminClaims.UserID == userID {
		http.Error(w, `{"error":"administrators cannot suspend their own account"}`, http.StatusBadRequest)
		return
	}

	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "Account suspended by administrator for policy violation."
	}

	now := time.Now()
	_, err := database.DB.ExecContext(r.Context(), `
		UPDATE users 
		SET account_status = 'suspended', is_active = 0, suspension_reason = ?, suspended_at = ?, updated_at = ?
		WHERE id = ?
	`, reason, now, now, userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_block_user", userID, fmt.Sprintf("Suspended: %s", reason))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":         "suspended",
		"user_id":        userID,
		"account_status": "suspended",
		"reason":         reason,
	})
}

// AdminUnblockUser restores a suspended user to active status.
func AdminUnblockUser(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	now := time.Now()
	_, err := database.DB.ExecContext(r.Context(), `
		UPDATE users 
		SET account_status = 'active', is_active = 1, suspension_reason = NULL, suspended_at = NULL, updated_at = ?
		WHERE id = ?
	`, now, userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_unblock_user", userID, "Restored account access")

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":         "active",
		"user_id":        userID,
		"account_status": "active",
	})
}

// AdminApproveUser approves a first-time registered creator.
func AdminApproveUser(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}

	now := time.Now()
	_, err := database.DB.ExecContext(r.Context(), `
		UPDATE users 
		SET account_status = 'active', is_active = 1, approved_at = ?, approved_by = ?, rejection_reason = NULL, updated_at = ?
		WHERE id = ?
	`, now, actor, now, userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	logger.LogAction(actor, "admin_approve_user", userID, "Creator account approved by administrator")

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":         "approved",
		"user_id":        userID,
		"account_status": "active",
	})
}

// AdminRejectUser rejects a first-time creator account application.
func AdminRejectUser(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "id")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "Account registration details did not meet platform verification guidelines."
	}

	now := time.Now()
	_, err := database.DB.ExecContext(r.Context(), `
		UPDATE users 
		SET account_status = 'rejected', is_active = 0, rejection_reason = ?, updated_at = ?
		WHERE id = ?
	`, reason, now, userID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}
	logger.LogAction(actor, "admin_reject_user", userID, fmt.Sprintf("Rejected: %s", reason))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":         "rejected",
		"user_id":        userID,
		"account_status": "rejected",
		"reason":         reason,
	})
}

type AdminUserAuditItem struct {
	ID                    string     `json:"id"`
	Email                 string     `json:"email"`
	Mobile                string     `json:"mobile"`
	Name                  string     `json:"name"`
	Age                   int        `json:"age"`
	Role                  string     `json:"role"`
	Tier                  string     `json:"tier"`
	IsActive              bool       `json:"is_active"`
	AccountStatus         string     `json:"account_status"`
	SuspensionReason      string     `json:"suspension_reason,omitempty"`
	SuspendedAt           *time.Time `json:"suspended_at,omitempty"`
	ApprovedAt            *time.Time `json:"approved_at,omitempty"`
	ApprovedBy            string     `json:"approved_by,omitempty"`
	RejectionReason       string     `json:"rejection_reason,omitempty"`
	WalletAmount          float64    `json:"wallet_amount"`
	ChannelName           string     `json:"channel_name"`
	ChannelLogo           string     `json:"channel_logo"`
	ChannelDescription    string     `json:"channel_description"`
	SilverRewardPaid      bool       `json:"silver_reward_paid"`
	SilverRewardPaidAt    *time.Time `json:"silver_reward_paid_at,omitempty"`
	GoldRewardPaid        bool       `json:"gold_reward_paid"`
	GoldRewardPaidAt      *time.Time `json:"gold_reward_paid_at,omitempty"`
	DiamondRewardPaid     bool       `json:"diamond_reward_paid"`
	DiamondRewardPaidAt   *time.Time `json:"diamond_reward_paid_at,omitempty"`
	ApprovedVideos        int        `json:"approved_videos"`
	QuotaCompleted        bool       `json:"quota_completed"`
	GoldQuotaCompleted    bool       `json:"gold_quota_completed"`
	DiamondQuotaCompleted bool       `json:"diamond_quota_completed"`
	IsKYCVerified         bool       `json:"is_kyc_verified"`
	MilestoneStatus       string     `json:"milestone_status"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

func AdminListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := database.DB.QueryContext(r.Context(), `
		SELECT u.id, COALESCE(u.email, ''), COALESCE(u.mobile, ''), u.name, COALESCE(u.age, 0), u.role, u.tier, 
		       u.is_active, COALESCE(u.account_status, 'active'), COALESCE(u.suspension_reason, ''),
		       u.suspended_at, u.approved_at, COALESCE(u.approved_by, ''), COALESCE(u.rejection_reason, ''),
		       u.wallet_amount, COALESCE(u.channel_name, ''), COALESCE(u.channel_logo, ''), 
		       COALESCE(u.channel_description, ''), 
		       COALESCE(u.silver_reward_paid, 0), u.silver_reward_paid_at, 
		       COALESCE(u.gold_reward_paid, 0), u.gold_reward_paid_at, 
		       COALESCE(u.diamond_reward_paid, 0), u.diamond_reward_paid_at, 
		       COALESCE(k.is_verified, 0), u.created_at, u.updated_at
		FROM users u
		LEFT JOIN user_kyc k ON u.id = k.user_id
		ORDER BY u.created_at DESC
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var auditList []AdminUserAuditItem
	for rows.Next() {
		var item AdminUserAuditItem
		var isActiveInt, isVerifiedInt, silverPaidInt, goldPaidInt, diamondPaidInt int
		if err := rows.Scan(
			&item.ID, &item.Email, &item.Mobile, &item.Name, &item.Age, &item.Role, &item.Tier,
			&isActiveInt, &item.AccountStatus, &item.SuspensionReason,
			&item.SuspendedAt, &item.ApprovedAt, &item.ApprovedBy, &item.RejectionReason,
			&item.WalletAmount, &item.ChannelName, &item.ChannelLogo,
			&item.ChannelDescription, 
			&silverPaidInt, &item.SilverRewardPaidAt,
			&goldPaidInt, &item.GoldRewardPaidAt,
			&diamondPaidInt, &item.DiamondRewardPaidAt,
			&isVerifiedInt, &item.CreatedAt, &item.UpdatedAt,
		); err == nil {
			item.IsActive = (isActiveInt == 1)
			item.SilverRewardPaid = (silverPaidInt == 1)
			item.GoldRewardPaid = (goldPaidInt == 1)
			item.DiamondRewardPaid = (diamondPaidInt == 1)
			item.IsKYCVerified = (isVerifiedInt == 1)
			auditList = append(auditList, item)
		}
	}
	rows.Close() // Explicitly release outer lock for SQLite concurrency

	for i := range auditList {
		// Count approved videos across duration buckets
		vRows, vErr := database.DB.QueryContext(r.Context(), "SELECT duration_minutes FROM videos WHERE user_id = ? AND status = 'approved'", auditList[i].ID)
		if vErr == nil {
			var count30, count20, count10, count5, count2 int
			for vRows.Next() {
				var d float64
				if err := vRows.Scan(&d); err == nil {
					auditList[i].ApprovedVideos++
					switch {
					case d >= 30.0:
						count30++
					case d >= 20.0:
						count20++
					case d >= 10.0:
						count10++
					case d >= 5.0:
						count5++
					default:
						count2++
					}
				}
			}
			vRows.Close()

			auditList[i].QuotaCompleted = (count30 >= 10 && count20 >= 10 && count10 >= 10 && count5 >= 10 && count2 >= 10)
			auditList[i].GoldQuotaCompleted = (count30 >= 25 && count20 >= 25 && count10 >= 25 && count5 >= 25 && count2 >= 25)
			auditList[i].DiamondQuotaCompleted = (count30 >= 50 && count20 >= 50 && count10 >= 50 && count5 >= 50 && count2 >= 50)
		}

		if auditList[i].AccountStatus == "pending_approval" {
			auditList[i].MilestoneStatus = "Account in Review (Pending Approval)"
		} else if auditList[i].AccountStatus == "suspended" {
			auditList[i].MilestoneStatus = "Temporarily Blocked"
		} else if auditList[i].AccountStatus == "rejected" {
			auditList[i].MilestoneStatus = "Application Rejected"
		} else if auditList[i].DiamondRewardPaid {
			auditList[i].MilestoneStatus = "Diamond Milestone Paid (₹10,000.00)"
		} else if auditList[i].DiamondQuotaCompleted {
			if auditList[i].IsKYCVerified {
				auditList[i].MilestoneStatus = "Diamond Eligible (Ready for Payout)"
			} else {
				auditList[i].MilestoneStatus = "Diamond Eligible (Pending Bank KYC)"
			}
		} else if auditList[i].GoldRewardPaid {
			auditList[i].MilestoneStatus = "Gold Milestone Paid (₹5,000.00)"
		} else if auditList[i].GoldQuotaCompleted {
			if auditList[i].IsKYCVerified {
				auditList[i].MilestoneStatus = "Gold Eligible (Ready for Payout)"
			} else {
				auditList[i].MilestoneStatus = "Gold Eligible (Pending Bank KYC)"
			}
		} else if auditList[i].SilverRewardPaid {
			auditList[i].MilestoneStatus = "Silver Milestone Paid (₹2,500.00)"
		} else if auditList[i].QuotaCompleted {
			if auditList[i].IsKYCVerified {
				auditList[i].MilestoneStatus = "Silver Eligible (Ready for Payout)"
			} else {
				auditList[i].MilestoneStatus = "Silver Eligible (Pending Bank KYC)"
			}
		} else {
			auditList[i].MilestoneStatus = fmt.Sprintf("Silver in Progress (%d/50 videos)", auditList[i].ApprovedVideos)
		}
	}

	if auditList == nil {
		auditList = []AdminUserAuditItem{}
	}
	jsonResponse(w, http.StatusOK, auditList)
}

// GetProfile returns the current logged-in user's profile with channel details
func GetProfile(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	var u models.User
	var activeInt, silverPaidInt, goldPaidInt, diamondPaidInt int
	err := database.DB.QueryRowContext(r.Context(), `
		SELECT id, COALESCE(email, ''), COALESCE(mobile, ''), name, COALESCE(age, 0), role, tier, is_active, 
		       COALESCE(account_status, 'active'), COALESCE(suspension_reason, ''), COALESCE(rejection_reason, ''),
		       wallet_amount, COALESCE(channel_name, ''), COALESCE(channel_logo, ''), 
		       COALESCE(channel_description, ''), COALESCE(silver_reward_paid, 0), 
		       COALESCE(gold_reward_paid, 0), COALESCE(diamond_reward_paid, 0),
		       silver_reward_paid_at, created_at, updated_at
		FROM users WHERE id = ?
	`, claims.UserID).Scan(
		&u.ID, &u.Email, &u.Mobile, &u.Name, &u.Age, &u.Role, &u.Tier, &activeInt,
		&u.AccountStatus, &u.SuspensionReason, &u.RejectionReason,
		&u.WalletAmount, &u.ChannelName, &u.ChannelLogo, &u.ChannelDescription,
		&silverPaidInt, &goldPaidInt, &diamondPaidInt, &u.SilverRewardPaidAt, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		jsonError(w, http.StatusNotFound, "user not found")
		return
	}

	u.IsActive = (activeInt == 1)
	u.SilverRewardPaid = (silverPaidInt == 1)
	u.GoldRewardPaid = (goldPaidInt == 1)
	u.DiamondRewardPaid = (diamondPaidInt == 1)
	jsonResponse(w, http.StatusOK, u)
}

// UpdateProfile updates personal information and creator channel branding
func UpdateProfile(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	var req struct {
		Name               string `json:"name"`
		Age                int    `json:"age"`
		Mobile             string `json:"mobile"`
		ChannelName        string `json:"channel_name"`
		ChannelDescription string `json:"channel_description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		http.Error(w, `{"error":"name cannot be empty"}`, http.StatusBadRequest)
		return
	}
	if req.Age < 0 || req.Age > 120 {
		http.Error(w, `{"error":"invalid age"}`, http.StatusBadRequest)
		return
	}
	mobile := strings.TrimSpace(req.Mobile)
	if mobile != "" && !regexp.MustCompile(`^\d{10}$`).MatchString(mobile) {
		http.Error(w, `{"error":"mobile must be a valid 10-digit number"}`, http.StatusBadRequest)
		return
	}

	channelName := strings.TrimSpace(req.ChannelName)
	if channelName == "" {
		channelName = name + "'s Channel"
	}
	channelDesc := strings.TrimSpace(req.ChannelDescription)

	var mobileVal interface{}
	if mobile != "" {
		mobileVal = mobile
	}
	now := time.Now()
	_, err := database.DB.ExecContext(r.Context(), `
		UPDATE users 
		SET name = ?, age = ?, mobile = ?, channel_name = ?, channel_description = ?, updated_at = ?
		WHERE id = ?
	`, name, req.Age, mobileVal, channelName, channelDesc, now, claims.UserID)

	if err != nil {
		jsonError(w, http.StatusConflict, "failed to update profile (mobile number may already be in use)")
		return
	}

	logger.LogAction(claims.UserID, "profile_updated", claims.UserID, fmt.Sprintf("Updated Name: %s, Age: %d, Channel: %s", name, req.Age, channelName))

	// Return updated user
	var u models.User
	var activeInt, silverPaidInt, goldPaidInt, diamondPaidInt int
	_ = database.DB.QueryRowContext(r.Context(), `
		SELECT id, COALESCE(email, ''), COALESCE(mobile, ''), name, COALESCE(age, 0), role, tier, is_active, 
		       COALESCE(account_status, 'active'), COALESCE(suspension_reason, ''), COALESCE(rejection_reason, ''),
		       wallet_amount, COALESCE(channel_name, ''), COALESCE(channel_logo, ''), 
		       COALESCE(channel_description, ''), COALESCE(silver_reward_paid, 0), 
		       COALESCE(gold_reward_paid, 0), COALESCE(diamond_reward_paid, 0),
		       silver_reward_paid_at, created_at, updated_at
		FROM users WHERE id = ?
	`, claims.UserID).Scan(
		&u.ID, &u.Email, &u.Mobile, &u.Name, &u.Age, &u.Role, &u.Tier, &activeInt,
		&u.AccountStatus, &u.SuspensionReason, &u.RejectionReason,
		&u.WalletAmount, &u.ChannelName, &u.ChannelLogo, &u.ChannelDescription,
		&silverPaidInt, &goldPaidInt, &diamondPaidInt, &u.SilverRewardPaidAt, &u.CreatedAt, &u.UpdatedAt,
	)
	u.IsActive = (activeInt == 1)
	u.SilverRewardPaid = (silverPaidInt == 1)
	u.GoldRewardPaid = (goldPaidInt == 1)
	u.DiamondRewardPaid = (diamondPaidInt == 1)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "success",
		"message": "Profile and channel settings updated successfully",
		"user":    u,
	})
}

// UploadChannelLogo handles uploading and updating a creator's channel logo
func UploadChannelLogo(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 5<<20) // 5MB strict limit
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		jsonError(w, http.StatusBadRequest, "logo upload must be 5MB or smaller")
		return
	}
	file, handler, err := r.FormFile("logo")
	if err != nil {
		file, handler, err = r.FormFile("file")
	}
	if err != nil {
		jsonError(w, http.StatusBadRequest, "file is required (field 'logo' or 'file')")
		return
	}
	defer file.Close()

	// Reject SVG/HTML to eliminate stored XSS on same-origin /logos/.
	ext := strings.ToLower(filepath.Ext(handler.Filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
		jsonError(w, http.StatusBadRequest, "invalid file type. Allowed: jpg, jpeg, png, webp")
		return
	}

	sniffBuf := make([]byte, 512)
	n, _ := file.Read(sniffBuf)
	detected := http.DetectContentType(sniffBuf[:n])
	if !strings.HasPrefix(detected, "image/jpeg") && !strings.HasPrefix(detected, "image/png") && !strings.HasPrefix(detected, "image/webp") {
		jsonError(w, http.StatusBadRequest, "uploaded file is not a valid raster image")
		return
	}

	_ = os.MkdirAll("data/logos", 0755)
	filename := fmt.Sprintf("logo_%s_%s%s", claims.UserID, randomID("img"), ext)
	dstPath := filepath.Join("data", "logos", filename)

	dst, err := os.Create(dstPath)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to save logo file")
		return
	}
	defer dst.Close()

	if _, err := dst.Write(sniffBuf[:n]); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to write logo file")
		return
	}
	if _, err := io.Copy(dst, io.LimitReader(file, 5<<20)); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to write logo file")
		return
	}

	logoURL := "/logos/" + filename
	if _, err := database.DB.ExecContext(r.Context(), "UPDATE users SET channel_logo = ?, updated_at = ? WHERE id = ?", logoURL, time.Now(), claims.UserID); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to update logo in database")
		return
	}

	logger.LogAction(claims.UserID, "channel_logo_uploaded", claims.UserID, logoURL)
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":   "success",
		"logo_url": logoURL,
		"message":  "Channel logo uploaded successfully",
	})
}

func GetWallet(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	userID := chi.URLParam(r, "id")
	if userID == "me" || userID == "" {
		userID = claims.UserID
	}
	// Prevent IDOR: only owner or administrator can inspect a wallet.
	if userID != claims.UserID && claims.Role != models.RoleAdmin {
		jsonError(w, http.StatusForbidden, "forbidden: cannot access another user's wallet")
		return
	}

	var balance float64
	err := database.DB.QueryRowContext(r.Context(), "SELECT wallet_amount FROM users WHERE id = ?", userID).Scan(&balance)
	if err != nil {
		jsonError(w, http.StatusNotFound, "user not found")
		return
	}

	fromParam := strings.TrimSpace(r.URL.Query().Get("from"))
	toParam := strings.TrimSpace(r.URL.Query().Get("to"))
	typeFilter := strings.TrimSpace(r.URL.Query().Get("type"))

	// 1. Lifetime Earnings & Pending Balances
	var lifetimeEarnings float64
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(SUM(amount), 0) FROM wallet_transactions WHERE user_id = ? AND type LIKE 'credit%'", userID).Scan(&lifetimeEarnings)

	var pendingWithdrawals float64
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(SUM(amount), 0) FROM payout_requests WHERE user_id = ? AND status IN ('pending', 'processing')", userID).Scan(&pendingWithdrawals)

	// Stream Breakdown
	var milestoneRewards, videoRoyalties, welcomeBonus float64
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(SUM(amount), 0) FROM wallet_transactions WHERE user_id = ? AND type LIKE '%milestone%'", userID).Scan(&milestoneRewards)
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(SUM(amount), 0) FROM wallet_transactions WHERE user_id = ? AND type LIKE '%video%'", userID).Scan(&videoRoyalties)
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COALESCE(SUM(amount), 0) FROM wallet_transactions WHERE user_id = ? AND type LIKE '%welcome%'", userID).Scan(&welcomeBonus)

	// KYC status check (decrypt + mask before responding)
	var isKYCVerified bool
	var kycBank, kycAccount string
	_ = database.DB.QueryRowContext(r.Context(), `
		SELECT is_verified, COALESCE(bank_name, ''), COALESCE(bank_account, '')
		FROM user_kyc WHERE user_id = ?
	`, userID).Scan(&isKYCVerified, &kycBank, &kycAccount)
	plainKycAccount, _ := kycCrypto.Decrypt(kycAccount)
	kycAccount = kycCrypto.MaskBankAccount(plainKycAccount)

	// 2. Build Filtered Query for Transactions and Period Sums
	txQuery := "SELECT id, user_id, amount, type, description, balance_after, created_at FROM wallet_transactions WHERE user_id = ?"
	periodCreditQuery := "SELECT COALESCE(SUM(amount), 0) FROM wallet_transactions WHERE user_id = ? AND type LIKE 'credit%'"
	periodDebitQuery := "SELECT COALESCE(SUM(amount), 0) FROM wallet_transactions WHERE user_id = ? AND type LIKE 'debit%'"

	txArgs := []interface{}{userID}
	periodArgs := []interface{}{userID}

	if fromParam != "" {
		txQuery += " AND created_at >= ?"
		periodCreditQuery += " AND created_at >= ?"
		periodDebitQuery += " AND created_at >= ?"
		// If only date is provided (YYYY-MM-DD), append start of day
		if len(fromParam) == 10 {
			fromParam += " 00:00:00"
		}
		txArgs = append(txArgs, fromParam)
		periodArgs = append(periodArgs, fromParam)
	}

	if toParam != "" {
		txQuery += " AND created_at <= ?"
		periodCreditQuery += " AND created_at <= ?"
		periodDebitQuery += " AND created_at <= ?"
		// If only date is provided (YYYY-MM-DD), append end of day
		if len(toParam) == 10 {
			toParam += " 23:59:59"
		}
		txArgs = append(txArgs, toParam)
		periodArgs = append(periodArgs, toParam)
	}

	var periodEarnings, periodWithdrawals float64
	_ = database.DB.QueryRowContext(r.Context(), periodCreditQuery, periodArgs...).Scan(&periodEarnings)
	_ = database.DB.QueryRowContext(r.Context(), periodDebitQuery, periodArgs...).Scan(&periodWithdrawals)

	if typeFilter == "credit" {
		txQuery += " AND type LIKE 'credit%'"
	} else if typeFilter == "debit" {
		txQuery += " AND type LIKE 'debit%'"
	}

	txQuery += " ORDER BY created_at DESC LIMIT 100"

	rows, err := database.DB.QueryContext(r.Context(), txQuery, txArgs...)
	var txs []models.WalletTransaction
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var tx models.WalletTransaction
			if scanErr := rows.Scan(&tx.ID, &tx.UserID, &tx.Amount, &tx.Type, &tx.Description, &tx.BalanceAfter, &tx.CreatedAt); scanErr == nil {
				txs = append(txs, tx)
			}
		}
	}
	if txs == nil {
		txs = []models.WalletTransaction{}
	}

	payoutUnlocked := isPayoutUnlocked(r.Context(), userID)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"user_id":                 userID,
		"balance":                 balance,
		"available_balance":       balance,
		"total_lifetime_earnings": lifetimeEarnings,
		"pending_withdrawals":     pendingWithdrawals,
		"period_earnings":         periodEarnings,
		"period_withdrawals":      periodWithdrawals,
		"payout_unlocked":         payoutUnlocked,
		"kyc_verified":            isKYCVerified,
		"kyc_bank":                kycBank,
		"kyc_account":             kycAccount,
		"breakdown": map[string]interface{}{
			"milestone_rewards": milestoneRewards,
			"video_royalties":   videoRoyalties,
			"welcome_bonus":     welcomeBonus,
		},
		"filter": map[string]interface{}{
			"from": fromParam,
			"to":   toParam,
			"type": typeFilter,
		},
		"transactions": txs,
	})
}
