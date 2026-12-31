package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/logger"
	"creator-monetization-backend/middleware"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

// cleanupVideoMedia removes master MP4, HLS directory, and local auto/uploaded thumbnail for a video.
func cleanupVideoMedia(videoID, thumbURL string) {
	if videoID != "" && !strings.Contains(videoID, "..") && !strings.ContainsAny(videoID, `/\`) {
		_ = os.Remove(filepath.Join("data", "masters", videoID+".mp4"))
		_ = os.RemoveAll(filepath.Join("data", "hls", videoID))
	}
	if strings.HasPrefix(thumbURL, "/thumbnails/") {
		base := filepath.Base(strings.TrimPrefix(thumbURL, "/thumbnails/"))
		if base != "." && base != "/" {
			_ = os.Remove(filepath.Join("data", "thumbnails", base))
		}
	}
}

// purgeUserRecords permanently removes a user's account, media files, and associated data.
func purgeUserRecords(ctx context.Context, userID string) error {
	// Gather disk files before deleting rows (close rows before follow-up SQLite execs).
	type mediaRef struct{ id, thumb string }
	var media []mediaRef
	if vRows, err := database.DB.QueryContext(ctx, "SELECT id, COALESCE(thumbnail_url, '') FROM videos WHERE user_id = ?", userID); err == nil {
		for vRows.Next() {
			var m mediaRef
			if vRows.Scan(&m.id, &m.thumb) == nil {
				media = append(media, m)
			}
		}
		vRows.Close()
	}
	var logoURL string
	_ = database.DB.QueryRowContext(ctx, "SELECT COALESCE(channel_logo, '') FROM users WHERE id = ?", userID).Scan(&logoURL)

	// Clean up non-FK auxiliary tables first
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM push_device_tokens WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE user_id = ? OR channel_id = ?", userID, userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM blocked_users WHERE user_id = ? OR blocked_user_id = ?", userID, userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM content_reports WHERE reporter_user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM subscriptions WHERE subscriber_id = ? OR creator_id = ?", userID, userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM video_likes WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM video_comments WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM user_kyc WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM wallet_transactions WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM payout_requests WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM support_threads WHERE user_id = ?", userID)
	_, _ = database.DB.ExecContext(ctx, "DELETE FROM videos WHERE user_id = ?", userID)

	_, err := database.DB.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID)
	if err == nil {
		for _, m := range media {
			cleanupVideoMedia(m.id, m.thumb)
		}
		if strings.HasPrefix(logoURL, "/logos/") {
			base := filepath.Base(strings.TrimPrefix(logoURL, "/logos/"))
			if base != "." && base != "/" {
				_ = os.Remove(filepath.Join("data", "logos", base))
			}
		}
	}
	return err
}

// DeleteOwnAccount lets an authenticated user permanently delete their own account in-app or on web.
func DeleteOwnAccount(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	var role string
	var email string
	err := database.DB.QueryRowContext(
		r.Context(),
		"SELECT role, COALESCE(email, '') FROM users WHERE id = ?",
		claims.UserID,
	).Scan(&role, &email)
	if err != nil {
		http.Error(w, `{"error":"account not found"}`, http.StatusNotFound)
		return
	}

	if role == "admin" {
		http.Error(w, `{"error":"administrator accounts cannot be self-deleted"}`, http.StatusForbidden)
		return
	}

	if err := purgeUserRecords(r.Context(), claims.UserID); err != nil {
		http.Error(w, `{"error":"failed to delete account records"}`, http.StatusInternalServerError)
		return
	}

	logger.LogAction(claims.UserID, "user_self_delete", claims.UserID, "User permanently deleted own account ("+email+")")
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "deleted",
		"message": "Your account and associated personal data have been permanently deleted.",
	})
}

// PublicDeleteAccount fulfills Google Play's external web Account Deletion URL requirement.
// Users can verify ownership via email + password OR email + 6-digit OTP.
func PublicDeleteAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		OTP      string `json:"otp"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json payload"}`, http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || !strings.Contains(email, "@") {
		http.Error(w, `{"error":"a valid registered email address is required"}`, http.StatusBadRequest)
		return
	}

	if req.Password == "" && strings.TrimSpace(req.OTP) == "" {
		http.Error(w, `{"error":"please provide your password or 6-digit email verification code"}`, http.StatusBadRequest)
		return
	}

	var userID, storedHash, role string
	err := database.DB.QueryRowContext(
		r.Context(),
		"SELECT id, COALESCE(password_hash, ''), role FROM users WHERE LOWER(TRIM(email)) = ?",
		email,
	).Scan(&userID, &storedHash, &role)
	if err != nil {
		http.Error(w, `{"error":"no account found with that email address"}`, http.StatusNotFound)
		return
	}

	if role == "admin" {
		http.Error(w, `{"error":"administrator accounts cannot be deleted via public portal"}`, http.StatusForbidden)
		return
	}

	verified := false
	if strings.TrimSpace(req.OTP) != "" {
		if verifyOTPCode(otpStore, &otpMutex, email, "delete_account", strings.TrimSpace(req.OTP)) {
			verified = true
		}
		if !verified {
			jsonError(w, http.StatusUnauthorized, "invalid or expired verification code")
			return
		}
	} else if req.Password != "" {
		if storedHash == "" || bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(req.Password)) != nil {
			jsonError(w, http.StatusUnauthorized, "incorrect password")
			return
		}
		verified = true
	}

	if !verified {
		http.Error(w, `{"error":"verification failed"}`, http.StatusUnauthorized)
		return
	}

	if err := purgeUserRecords(r.Context(), userID); err != nil {
		http.Error(w, `{"error":"failed to delete account data"}`, http.StatusInternalServerError)
		return
	}

	logger.LogAction(userID, "web_public_delete_account", userID, "Deleted via public web portal. Reason: "+strings.TrimSpace(req.Reason))
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "deleted",
		"message": "Your Aura Entertainment account and associated personal data have been permanently deleted.",
	})
}

// SubmitContentReport lets users flag objectionable videos, comments, or creators (Play Store UGC requirement).
func SubmitContentReport(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"please sign in to submit a report"}`, http.StatusUnauthorized)
		return
	}

	var req struct {
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Reason     string `json:"reason"`
		Details    string `json:"details"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json payload"}`, http.StatusBadRequest)
		return
	}

	targetType := strings.ToLower(strings.TrimSpace(req.TargetType))
	targetID := strings.TrimSpace(req.TargetID)
	reason := strings.TrimSpace(req.Reason)
	details := strings.TrimSpace(req.Details)

	if targetType != "video" && targetType != "comment" && targetType != "user" {
		http.Error(w, `{"error":"target_type must be video, comment, or user"}`, http.StatusBadRequest)
		return
	}
	if targetID == "" || reason == "" {
		http.Error(w, `{"error":"target_id and reason are required"}`, http.StatusBadRequest)
		return
	}

	reportID := randomID("rpt")
	now := time.Now()
	_, err := database.DB.ExecContext(r.Context(), `
		INSERT INTO content_reports (id, reporter_user_id, target_type, target_id, reason, details, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?)
	`, reportID, claims.UserID, targetType, targetID, reason, details, now, now)
	if err != nil {
		http.Error(w, `{"error":"failed to record content report"}`, http.StatusInternalServerError)
		return
	}

	logger.LogAction(claims.UserID, "content_reported", targetID, targetType+": "+reason)
	jsonResponse(w, http.StatusCreated, map[string]interface{}{
		"status":    "submitted",
		"report_id": reportID,
		"message":   "Report received. Our moderation team reviews flagged content within 24 hours.",
	})
}

// BlockUser lets a user block another creator/user so their content is hidden (Play Store UGC requirement).
func BlockUser(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	targetID := strings.TrimSpace(chi.URLParam(r, "id"))
	if targetID == "" || targetID == claims.UserID {
		http.Error(w, `{"error":"invalid target user"}`, http.StatusBadRequest)
		return
	}

	now := time.Now()
	var query string
	if database.DriverName == "mysql" {
		query = "INSERT IGNORE INTO blocked_users (user_id, blocked_user_id, created_at) VALUES (?, ?, ?)"
	} else {
		query = "INSERT OR IGNORE INTO blocked_users (user_id, blocked_user_id, created_at) VALUES (?, ?, ?)"
	}

	if _, err := database.DB.ExecContext(r.Context(), query, claims.UserID, targetID, now); err != nil {
		http.Error(w, `{"error":"failed to block user"}`, http.StatusInternalServerError)
		return
	}

	logger.LogAction(claims.UserID, "user_blocked_creator", targetID, "Blocked creator content")
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":          "blocked",
		"blocked_user_id": targetID,
	})
}

// UnblockUser removes a creator/user from the caller's block list.
func UnblockUser(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	targetID := strings.TrimSpace(chi.URLParam(r, "id"))
	_, _ = database.DB.ExecContext(
		r.Context(),
		"DELETE FROM blocked_users WHERE user_id = ? AND blocked_user_id = ?",
		claims.UserID, targetID,
	)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":          "unblocked",
		"blocked_user_id": targetID,
	})
}

// ListBlockedUsers returns IDs of creators/users blocked by the authenticated user.
func ListBlockedUsers(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	rows, err := database.DB.QueryContext(
		r.Context(),
		"SELECT blocked_user_id FROM blocked_users WHERE user_id = ?",
		claims.UserID,
	)
	if err != nil {
		jsonResponse(w, http.StatusOK, []string{})
		return
	}
	defer rows.Close()

	blocked := make([]string, 0)
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil && id != "" {
			blocked = append(blocked, id)
		}
	}
	jsonResponse(w, http.StatusOK, blocked)
}

// AdminListReports lists user-submitted UGC reports for moderation review.
func AdminListReports(w http.ResponseWriter, r *http.Request) {
	rows, err := database.DB.QueryContext(r.Context(), `
		SELECT id, reporter_user_id, target_type, target_id, reason, COALESCE(details, ''), status, created_at
		FROM content_reports
		ORDER BY created_at DESC
		LIMIT 200
	`)
	if err != nil {
		http.Error(w, `{"error":"failed to fetch reports"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	reports := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, reporterID, targetType, targetID, reason, details, status string
		var createdAtRaw interface{}
		if rows.Scan(&id, &reporterID, &targetType, &targetID, &reason, &details, &status, &createdAtRaw) == nil {
			reports = append(reports, map[string]interface{}{
				"id":               id,
				"reporter_user_id": reporterID,
				"target_type":      targetType,
				"target_id":        targetID,
				"reason":           reason,
				"details":          details,
				"status":           status,
				"created_at":       parseDBTime(createdAtRaw),
			})
		}
	}
	jsonResponse(w, http.StatusOK, reports)
}

// AdminResolveReport marks a UGC report as reviewed/resolved/dismissed.
func AdminResolveReport(w http.ResponseWriter, r *http.Request) {
	reportID := chi.URLParam(r, "id")
	adminClaims := middleware.GetUserFromContext(r)
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != "resolved" && status != "dismissed" && status != "pending" {
		status = "resolved"
	}
	actor := "admin"
	if adminClaims != nil {
		actor = adminClaims.UserID
	}

	_, err := database.DB.ExecContext(
		r.Context(),
		"UPDATE content_reports SET status = ?, reviewed_by = ?, updated_at = ? WHERE id = ?",
		status, actor, time.Now(), reportID,
	)
	if err != nil {
		http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"id":     reportID,
		"status": status,
	})
}
