package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"
	kycCrypto "creator-monetization-backend/services/crypto"

	"github.com/go-chi/chi/v5"
	_ "modernc.org/sqlite"
)

func setupSingleConnAuditDB(t *testing.T) func() {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Reproduce real SQLite single-connection pool to catch nested-query deadlocks.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	prevDB, prevDriver := database.DB, database.DriverName
	database.DB = db
	database.DriverName = "sqlite"

	ddl := `
	CREATE TABLE users (
		id TEXT PRIMARY KEY,
		email TEXT UNIQUE,
		mobile TEXT UNIQUE,
		age INTEGER DEFAULT 0,
		password_hash TEXT,
		name TEXT NOT NULL,
		channel_name TEXT,
		channel_logo TEXT,
		channel_description TEXT,
		role TEXT NOT NULL DEFAULT 'user',
		tier TEXT NOT NULL DEFAULT 'silver',
		is_active INTEGER NOT NULL DEFAULT 1,
		account_status TEXT DEFAULT 'active',
		suspension_reason TEXT,
		rejection_reason TEXT,
		wallet_amount REAL NOT NULL DEFAULT 0,
		silver_reward_paid INTEGER DEFAULT 0,
		silver_reward_paid_at DATETIME,
		gold_reward_paid INTEGER DEFAULT 0,
		gold_reward_paid_at DATETIME,
		diamond_reward_paid INTEGER DEFAULT 0,
		diamond_reward_paid_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE videos (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		creator_name TEXT NOT NULL,
		creator_tier TEXT NOT NULL DEFAULT 'silver',
		title TEXT NOT NULL,
		description TEXT,
		category TEXT NOT NULL,
		video_type TEXT DEFAULT 'landscape',
		duration_minutes REAL NOT NULL,
		video_url TEXT,
		hls_url TEXT,
		thumbnail_url TEXT,
		status TEXT NOT NULL DEFAULT 'pending_review',
		transcode_status TEXT DEFAULT 'ready',
		reject_reason TEXT,
		views_count INTEGER DEFAULT 0,
		likes_count INTEGER DEFAULT 0,
		shares_count INTEGER DEFAULT 0,
		comments_count INTEGER DEFAULT 0,
		total_watch_mins REAL DEFAULT 0,
		total_earned REAL DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE subscriptions (
		id TEXT PRIMARY KEY,
		subscriber_id TEXT NOT NULL,
		creator_id TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (subscriber_id, creator_id)
	);
	CREATE TABLE video_likes (
		id TEXT PRIMARY KEY,
		video_id TEXT NOT NULL,
		user_id TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE (video_id, user_id)
	);
	CREATE TABLE user_kyc (
		user_id TEXT PRIMARY KEY,
		aadhaar_number TEXT NOT NULL,
		pan_number TEXT NOT NULL,
		bank_account TEXT NOT NULL,
		ifsc_code TEXT NOT NULL,
		bank_name TEXT NOT NULL,
		account_holder TEXT NOT NULL,
		is_verified INTEGER DEFAULT 0,
		verified_at DATETIME,
		rejection_reason TEXT,
		reviewed_by TEXT,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE payout_requests (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		amount REAL NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		cf_transfer_id TEXT,
		cf_reference_id TEXT,
		beneficiary_name TEXT,
		bank_account TEXT,
		ifsc TEXT,
		utr_number TEXT,
		failure_reason TEXT,
		processed_by TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE wallet_transactions (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		amount REAL NOT NULL,
		type TEXT NOT NULL,
		description TEXT,
		balance_after REAL NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE platform_settings (
		setting_key TEXT PRIMARY KEY,
		setting_value TEXT NOT NULL,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	`
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("ddl: %v", err)
	}
	return func() {
		db.Close()
		database.DB = prevDB
		database.DriverName = prevDriver
	}
}

func withClaims(req *http.Request, id string, role models.UserRole) *http.Request {
	return req.WithContext(context.WithValue(req.Context(), middleware.UserContextKey, &middleware.Claims{
		UserID: id,
		Role:   role,
	}))
}

func TestListVideosBlocksUnapprovedForGuestsAndOthers(t *testing.T) {
	cleanup := setupSingleConnAuditDB(t)
	defer cleanup()

	_, err := database.DB.Exec(`
		INSERT INTO users (id, email, name, role, tier) VALUES
		('owner-1', 'owner@test.com', 'Owner', 'user', 'silver'),
		('other-1', 'other@test.com', 'Other', 'user', 'silver'),
		('admin-1', 'admin@test.com', 'Admin', 'admin', 'diamond');
		INSERT INTO videos (id, user_id, creator_name, title, category, duration_minutes, status) VALUES
		('vid-app', 'owner-1', 'Owner', 'Approved', 'self', 5, 'approved'),
		('vid-pend', 'owner-1', 'Owner', 'Pending', 'self', 5, 'pending_review');
	`)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Guest trying ?status=all and ?id=vid-pend must not see pending video.
	for _, url := range []string{"/api/videos?status=all", "/api/videos?status=pending_review", "/api/videos?id=vid-pend", "/api/videos?creator_id=owner-1"} {
		rec := httptest.NewRecorder()
		ListVideos(rec, httptest.NewRequest(http.MethodGet, url, nil))
		var list []models.Video
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		for _, v := range list {
			if v.ID == "vid-pend" {
				t.Fatalf("guest leaked pending video on %s", url)
			}
		}
	}

	// Another signed-in user must not see pending video.
	recOther := httptest.NewRecorder()
	ListVideos(recOther, withClaims(httptest.NewRequest(http.MethodGet, "/api/videos?creator_id=owner-1&status=all", nil), "other-1", models.RoleUser))
	var otherList []models.Video
	_ = json.Unmarshal(recOther.Body.Bytes(), &otherList)
	if len(otherList) != 1 || otherList[0].ID != "vid-app" {
		t.Fatalf("other user expected only vid-app, got %+v", otherList)
	}

	// Owner querying own creator_id sees both.
	recOwner := httptest.NewRecorder()
	ListVideos(recOwner, withClaims(httptest.NewRequest(http.MethodGet, "/api/videos?creator_id=owner-1&status=all", nil), "owner-1", models.RoleUser))
	var ownerList []models.Video
	_ = json.Unmarshal(recOwner.Body.Bytes(), &ownerList)
	if len(ownerList) != 2 {
		t.Fatalf("owner expected 2 videos, got %d", len(ownerList))
	}

	// Admin sees both.
	recAdmin := httptest.NewRecorder()
	ListVideos(recAdmin, withClaims(httptest.NewRequest(http.MethodGet, "/api/videos?status=all", nil), "admin-1", models.RoleAdmin))
	var adminList []models.Video
	_ = json.Unmarshal(recAdmin.Body.Bytes(), &adminList)
	if len(adminList) != 2 {
		t.Fatalf("admin expected 2 videos, got %d", len(adminList))
	}
}

func TestSingleConnSQLiteNoDeadlockAndAtomicMilestone(t *testing.T) {
	cleanup := setupSingleConnAuditDB(t)
	defer cleanup()

	_, err := database.DB.Exec(`
		INSERT INTO users (id, email, mobile, name, role, tier, wallet_amount, silver_reward_paid) VALUES
		('u-sub', 'sub@test.com', NULL, 'Sub', 'user', 'silver', 0, 0),
		('u-cr', 'cr@test.com', NULL, 'Creator', 'user', 'gold', 100, 0);
		INSERT INTO subscriptions (id, subscriber_id, creator_id) VALUES ('s1', 'u-sub', 'u-cr');
		INSERT INTO user_kyc (user_id, aadhaar_number, pan_number, bank_account, ifsc_code, bank_name, account_holder, is_verified)
		VALUES ('u-cr', 'enc', 'enc', 'enc', 'HDFC0001234', 'HDFC', 'Creator', 1);
	`)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Seed 10 approved videos per bucket (50 total) for Silver milestone.
	for _, d := range []float64{30, 20, 10, 5, 2} {
		for i := 0; i < 10; i++ {
			_, err := database.DB.Exec(
				"INSERT INTO videos (id, user_id, creator_name, title, category, duration_minutes, status) VALUES (?, 'u-cr', 'Creator', 'T', 'self', ?, 'approved')",
				randomID("vid"), d,
			)
			if err != nil {
				t.Fatalf("seed video: %v", err)
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. ListSubscriptions must not deadlock on MaxOpenConns(1).
	subReq := withClaims(httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil).WithContext(ctx), "u-sub", models.RoleUser)
	subRec := httptest.NewRecorder()
	ListSubscriptions(subRec, subReq)
	if subRec.Code != http.StatusOK {
		t.Fatalf("ListSubscriptions status=%d body=%s", subRec.Code, subRec.Body.String())
	}

	// 2. CalculateCreatorEligibility must not deadlock and must not downgrade gold -> silver.
	elig, err := CalculateCreatorEligibility(ctx, "u-cr")
	if err != nil {
		t.Fatalf("CalculateCreatorEligibility: %v", err)
	}
	if elig.CurrentTier != models.TierGold {
		t.Fatalf("expected gold tier preserved, got %s", elig.CurrentTier)
	}

	// 3. EvaluateAndAwardSilverReward must award exactly once.
	awarded1, amt1, _, err1 := EvaluateAndAwardSilverReward(ctx, "u-cr")
	awarded2, _, _, err2 := EvaluateAndAwardSilverReward(ctx, "u-cr")
	if err1 != nil || err2 != nil {
		t.Fatalf("award errs: %v, %v", err1, err2)
	}
	if !awarded1 || amt1 != 2500 || awarded2 {
		t.Fatalf("expected single award 2500, got (%v, %.2f) and second=%v", awarded1, amt1, awarded2)
	}
	var bal float64
	_ = database.DB.QueryRow("SELECT wallet_amount FROM users WHERE id = 'u-cr'").Scan(&bal)
	if bal != 2600 {
		t.Fatalf("expected balance 2600, got %.2f", bal)
	}
}

func TestAdminKYCAndPayoutsIncludeNullEmailOrMobile(t *testing.T) {
	cleanup := setupSingleConnAuditDB(t)
	defer cleanup()

	enc, _ := kycCrypto.Encrypt("123456789012")
	_, err := database.DB.Exec(`
		INSERT INTO users (id, email, mobile, name, role, tier) VALUES
		('u-email', 'only@test.com', NULL, 'Email Only', 'user', 'silver'),
		('u-mob', NULL, '9876543210', 'Mobile Only', 'user', 'silver');
		INSERT INTO user_kyc (user_id, aadhaar_number, pan_number, bank_account, ifsc_code, bank_name, account_holder, is_verified) VALUES
		('u-email', ?, ?, ?, 'HDFC0001234', 'HDFC', 'Email Only', 0),
		('u-mob', ?, ?, ?, 'HDFC0001234', 'HDFC', 'Mobile Only', 0);
		INSERT INTO payout_requests (id, user_id, amount, status, bank_account, ifsc, beneficiary_name) VALUES
		('p-1', 'u-email', 500, 'pending', ?, 'HDFC0001234', 'Email Only'),
		('p-2', 'u-mob', 600, 'pending', ?, 'HDFC0001234', 'Mobile Only');
	`, enc, enc, enc, enc, enc, enc, enc, enc)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	kycRec := httptest.NewRecorder()
	AdminListKYC(kycRec, httptest.NewRequest(http.MethodGet, "/api/admin/kyc", nil))
	var kycItems []map[string]interface{}
	_ = json.Unmarshal(kycRec.Body.Bytes(), &kycItems)
	if len(kycItems) != 2 {
		t.Fatalf("expected 2 KYC items (including NULL mobile/email), got %d", len(kycItems))
	}

	payRec := httptest.NewRecorder()
	AdminListPayouts(payRec, httptest.NewRequest(http.MethodGet, "/api/admin/payouts", nil))
	var payItems []map[string]interface{}
	_ = json.Unmarshal(payRec.Body.Bytes(), &payItems)
	if len(payItems) != 2 {
		t.Fatalf("expected 2 payout items (including NULL mobile/email), got %d", len(payItems))
	}
}

func TestOTPPurposeSeparationAndAttemptLockout(t *testing.T) {
	store := map[string]OTPRecord{}
	var mu sync.RWMutex
	store["user@test.com"] = OTPRecord{
		Code:      "654321",
		Purpose:   "login",
		Attempts:  0,
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}

	// Wrong purpose must fail and not satisfy delete_account.
	if verifyOTPCode(store, &mu, "user@test.com", "delete_account", "654321") {
		t.Fatal("login OTP must not verify for delete_account")
	}

	// Reset fresh record and exceed max attempts.
	store["user@test.com"] = OTPRecord{
		Code:      "111222",
		Purpose:   "login",
		Attempts:  0,
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}
	for i := 0; i < maxOTPAttempts; i++ {
		if verifyOTPCode(store, &mu, "user@test.com", "login", "000000") {
			t.Fatal("wrong OTP must fail")
		}
	}
	// Even the real code must now be rejected after lockout.
	if verifyOTPCode(store, &mu, "user@test.com", "login", "111222") {
		t.Fatal("OTP must be invalidated after max failed attempts")
	}
}

func TestGetCreatorEligibilityAuthAndIDOR(t *testing.T) {
	cleanup := setupSingleConnAuditDB(t)
	defer cleanup()

	_, _ = database.DB.Exec(`INSERT INTO users (id, email, name, role, tier) VALUES ('u-a', 'a@t.com', 'A', 'user', 'silver'), ('u-b', 'b@t.com', 'B', 'user', 'silver')`)

	r := chi.NewRouter()
	r.Get("/api/creator/{id}/eligibility", GetCreatorEligibility)

	recUnauth := httptest.NewRecorder()
	r.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/api/creator/u-b/eligibility", nil))
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth eligibility, got %d", recUnauth.Code)
	}

	recIDOR := httptest.NewRecorder()
	r.ServeHTTP(recIDOR, withClaims(httptest.NewRequest(http.MethodGet, "/api/creator/u-b/eligibility", nil), "u-a", models.RoleUser))
	if recIDOR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-user eligibility, got %d", recIDOR.Code)
	}

	recSelf := httptest.NewRecorder()
	r.ServeHTTP(recSelf, withClaims(httptest.NewRequest(http.MethodGet, "/api/creator/u-a/eligibility", nil), "u-a", models.RoleUser))
	if recSelf.Code != http.StatusOK {
		t.Fatalf("expected 200 for self eligibility, got %d", recSelf.Code)
	}
}

