package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/logger"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"
	kycCrypto "creator-monetization-backend/services/crypto"
	"creator-monetization-backend/services/push"

	"github.com/go-chi/chi/v5"
)

// isPayoutUnlocked returns true only after the creator has reached their first
// milestone (Silver reward paid or all 5 Silver duration buckets satisfied).
func isPayoutUnlocked(ctx context.Context, userID string) bool {
	var silverPaid int
	if err := database.DB.QueryRowContext(ctx, "SELECT COALESCE(silver_reward_paid, 0) FROM users WHERE id = ?", userID).Scan(&silverPaid); err == nil && silverPaid == 1 {
		return true
	}
	elig, err := CalculateCreatorEligibility(ctx, userID)
	if err != nil || elig == nil {
		return false
	}
	return elig.IsMonetized
}

// SubmitKYC allows an authenticated creator to submit their Aadhaar, PAN, and Bank details.
// Sensitive fields are encrypted at rest with AES-256-GCM before storage.
func SubmitKYC(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req struct {
		AadhaarNumber   string `json:"aadhaar_number"`
		PANNumber       string `json:"pan_number"`
		BankAccount     string `json:"bank_account"`
		IFSCCode        string `json:"ifsc_code"`
		BankName        string `json:"bank_name"`
		AccountHolder   string `json:"account_holder"`
		AgreementAgreed bool   `json:"agreement_agreed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}

	aadhaar := strings.TrimSpace(req.AadhaarNumber)
	pan := strings.ToUpper(strings.TrimSpace(req.PANNumber))
	account := strings.TrimSpace(req.BankAccount)
	ifsc := strings.ToUpper(strings.TrimSpace(req.IFSCCode))
	bankName := strings.TrimSpace(req.BankName)
	holder := strings.TrimSpace(req.AccountHolder)

	if !regexp.MustCompile(`^\d{12}$`).MatchString(aadhaar) {
		jsonError(w, http.StatusBadRequest, "aadhaar number must be exactly 12 digits")
		return
	}
	if !regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]{1}$`).MatchString(pan) {
		jsonError(w, http.StatusBadRequest, "invalid PAN number format (e.g. ABCDE1234F)")
		return
	}
	if !regexp.MustCompile(`^\d{9,18}$`).MatchString(account) {
		jsonError(w, http.StatusBadRequest, "bank account number must be between 9 and 18 digits")
		return
	}
	if !regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`).MatchString(ifsc) {
		jsonError(w, http.StatusBadRequest, "invalid IFSC code (e.g. HDFC0001234)")
		return
	}
	if bankName == "" || holder == "" {
		jsonError(w, http.StatusBadRequest, "bank name and account holder name are required")
		return
	}
	if !req.AgreementAgreed {
		jsonError(w, http.StatusBadRequest, "you must agree to the creator payout terms")
		return
	}

	encAadhaar, err := kycCrypto.Encrypt(aadhaar)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to protect kyc details")
		return
	}
	encPAN, err := kycCrypto.Encrypt(pan)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to protect kyc details")
		return
	}
	encAccount, err := kycCrypto.Encrypt(account)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to protect kyc details")
		return
	}

	now := time.Now()
	query := `
		INSERT INTO user_kyc (user_id, aadhaar_number, pan_number, bank_account, ifsc_code, bank_name, account_holder, agreement_agreed, is_verified, verified_at, rejection_reason, reviewed_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, NULL, '', '', ?)
	`
	if database.DriverName == "mysql" {
		query += ` ON DUPLICATE KEY UPDATE
			aadhaar_number = VALUES(aadhaar_number),
			pan_number = VALUES(pan_number),
			bank_account = VALUES(bank_account),
			ifsc_code = VALUES(ifsc_code),
			bank_name = VALUES(bank_name),
			account_holder = VALUES(account_holder),
			agreement_agreed = 1,
			is_verified = 0,
			verified_at = NULL,
			rejection_reason = '',
			reviewed_by = '',
			updated_at = VALUES(updated_at)`
	} else {
		query = `
			INSERT OR REPLACE INTO user_kyc (user_id, aadhaar_number, pan_number, bank_account, ifsc_code, bank_name, account_holder, agreement_agreed, is_verified, verified_at, rejection_reason, reviewed_by, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, NULL, '', '', ?)
		`
	}

	if _, err := database.DB.ExecContext(r.Context(), query, claims.UserID, encAadhaar, encPAN, encAccount, ifsc, bankName, holder, now); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to save kyc")
		return
	}

	// Never log PAN, Aadhaar, or bank account numbers.
	logger.LogAction(claims.UserID, "kyc_submitted", claims.UserID, fmt.Sprintf("Bank: %s", bankName))
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":  "success",
		"message": "KYC documents submitted successfully. Verification takes up to 24 hours.",
	})
}

// GetKYC retrieves the masked KYC verification status for the current user.
func GetKYC(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var kyc models.UserKYC
	var rejReason, revBy string
	var rawAadhaar, rawPAN, rawAccount string
	err := database.DB.QueryRowContext(r.Context(), `
		SELECT user_id, aadhaar_number, pan_number, bank_account, ifsc_code, bank_name, account_holder,
		       agreement_agreed, is_verified, verified_at, COALESCE(rejection_reason, ''), COALESCE(reviewed_by, ''), updated_at
		FROM user_kyc
		WHERE user_id = ?
	`, claims.UserID).Scan(
		&kyc.UserID, &rawAadhaar, &rawPAN, &rawAccount, &kyc.IFSCCode,
		&kyc.BankName, &kyc.AccountHolder, &kyc.AgreementAgreed, &kyc.IsVerified, &kyc.VerifiedAt,
		&rejReason, &revBy, &kyc.UpdatedAt,
	)

	if err != nil {
		jsonResponse(w, http.StatusOK, map[string]interface{}{
			"submitted": false,
			"kyc":       nil,
		})
		return
	}

	plainAadhaar, _ := kycCrypto.Decrypt(rawAadhaar)
	plainPAN, _ := kycCrypto.Decrypt(rawPAN)
	plainAccount, _ := kycCrypto.Decrypt(rawAccount)

	kyc.AadhaarNumber = kycCrypto.MaskAadhaar(plainAadhaar)
	kyc.PANNumber = kycCrypto.MaskPAN(plainPAN)
	kyc.BankAccount = kycCrypto.MaskBankAccount(plainAccount)
	kyc.RejectionReason = rejReason
	kyc.ReviewedBy = revBy

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"submitted": true,
		"kyc":       kyc,
	})
}

// AdminListKYC lists submitted creator KYC records with Aadhaar/PAN/bank numbers masked by default.
func AdminListKYC(w http.ResponseWriter, r *http.Request) {
	statusFilter := r.URL.Query().Get("status")
	query := `
		SELECT k.user_id, u.name, COALESCE(u.email, ''), COALESCE(u.mobile, ''), u.tier, COALESCE(u.channel_name, ''),
		       k.aadhaar_number, k.pan_number, k.bank_account, k.ifsc_code, k.bank_name, k.account_holder,
		       k.is_verified, k.verified_at, COALESCE(k.rejection_reason, ''), COALESCE(k.reviewed_by, ''), k.updated_at
		FROM user_kyc k
		JOIN users u ON k.user_id = u.id
	`
	if statusFilter == "pending" {
		query += " WHERE k.is_verified = 0 AND (k.rejection_reason = '' OR k.rejection_reason IS NULL)"
	} else if statusFilter == "verified" {
		query += " WHERE k.is_verified = 1"
	} else if statusFilter == "rejected" {
		query += " WHERE k.is_verified = 0 AND k.rejection_reason != '' AND k.rejection_reason IS NOT NULL"
	}
	query += " ORDER BY k.is_verified ASC, k.updated_at DESC"

	rows, err := database.DB.QueryContext(r.Context(), query)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to load kyc records")
		return
	}
	defer rows.Close()

	type AdminKYCItem struct {
		UserID          string     `json:"user_id"`
		Name            string     `json:"name"`
		Email           string     `json:"email"`
		Mobile          string     `json:"mobile"`
		Tier            string     `json:"tier"`
		ChannelName     string     `json:"channel_name"`
		AadhaarNumber   string     `json:"aadhaar_number"`
		PANNumber       string     `json:"pan_number"`
		BankAccount     string     `json:"bank_account"`
		IFSCCode        string     `json:"ifsc_code"`
		BankName        string     `json:"bank_name"`
		AccountHolder   string     `json:"account_holder"`
		IsVerified      bool       `json:"is_verified"`
		VerifiedAt      *time.Time `json:"verified_at,omitempty"`
		RejectionReason string     `json:"rejection_reason,omitempty"`
		ReviewedBy      string     `json:"reviewed_by,omitempty"`
		UpdatedAt       *time.Time `json:"updated_at,omitempty"`
	}

	list := make([]AdminKYCItem, 0)
	for rows.Next() {
		var item AdminKYCItem
		var rejReason, revBy string
		var rawAadhaar, rawPAN, rawAccount string
		if err := rows.Scan(
			&item.UserID, &item.Name, &item.Email, &item.Mobile, &item.Tier, &item.ChannelName,
			&rawAadhaar, &rawPAN, &rawAccount, &item.IFSCCode,
			&item.BankName, &item.AccountHolder, &item.IsVerified, &item.VerifiedAt,
			&rejReason, &revBy, &item.UpdatedAt,
		); err == nil {
			plainAadhaar, _ := kycCrypto.Decrypt(rawAadhaar)
			plainPAN, _ := kycCrypto.Decrypt(rawPAN)
			plainAccount, _ := kycCrypto.Decrypt(rawAccount)
			item.AadhaarNumber = kycCrypto.MaskAadhaar(plainAadhaar)
			item.PANNumber = kycCrypto.MaskPAN(plainPAN)
			item.BankAccount = kycCrypto.MaskBankAccount(plainAccount)
			item.RejectionReason = rejReason
			item.ReviewedBy = revBy
			list = append(list, item)
		}
	}

	jsonResponse(w, http.StatusOK, list)
}

// AdminRevealKYC explicitly decrypts and returns a creator's full KYC/bank details
// for manual verification or off-platform bank settlement, recording an audit log entry.
func AdminRevealKYC(w http.ResponseWriter, r *http.Request) {
	targetUserID := chi.URLParam(r, "id")
	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil && adminClaims.UserID != "" {
		actor = adminClaims.UserID
	}

	var rawAadhaar, rawPAN, rawAccount, ifsc, bankName, holder string
	err := database.DB.QueryRowContext(r.Context(), `
		SELECT aadhaar_number, pan_number, bank_account, ifsc_code, bank_name, account_holder
		FROM user_kyc
		WHERE user_id = ?
	`, targetUserID).Scan(&rawAadhaar, &rawPAN, &rawAccount, &ifsc, &bankName, &holder)
	if err != nil {
		jsonError(w, http.StatusNotFound, "kyc record not found")
		return
	}

	aadhaar, err1 := kycCrypto.Decrypt(rawAadhaar)
	pan, err2 := kycCrypto.Decrypt(rawPAN)
	account, err3 := kycCrypto.Decrypt(rawAccount)
	if err1 != nil || err2 != nil || err3 != nil {
		jsonError(w, http.StatusInternalServerError, "failed to decrypt kyc record")
		return
	}

	// Audit every reveal without writing the secret values themselves.
	logger.LogAction(actor, "admin_reveal_kyc", targetUserID, "Admin viewed decrypted KYC/bank details for settlement")
	w.Header().Set("Cache-Control", "no-store")
	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"user_id":        targetUserID,
		"aadhaar_number": aadhaar,
		"pan_number":     pan,
		"bank_account":   account,
		"ifsc_code":      ifsc,
		"bank_name":      bankName,
		"account_holder": holder,
	})
}

// AdminVerifyKYC approves or rejects creator KYC.
func AdminVerifyKYC(w http.ResponseWriter, r *http.Request) {
	targetUserID := chi.URLParam(r, "id")
	var req struct {
		Approve         bool   `json:"approve"`
		RejectionReason string `json:"rejection_reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil && adminClaims.UserID != "" {
		actor = adminClaims.UserID
	}

	now := time.Now()
	var err error
	if req.Approve {
		_, err = database.DB.ExecContext(r.Context(), `
			UPDATE user_kyc
			SET is_verified = 1, verified_at = ?, rejection_reason = '', reviewed_by = ?, updated_at = ?
			WHERE user_id = ?
		`, now, actor, now, targetUserID)
	} else {
		reason := strings.TrimSpace(req.RejectionReason)
		if reason == "" {
			reason = "Document verification incomplete or mismatched"
		}
		_, err = database.DB.ExecContext(r.Context(), `
			UPDATE user_kyc
			SET is_verified = 0, verified_at = NULL, rejection_reason = ?, reviewed_by = ?, updated_at = ?
			WHERE user_id = ?
		`, reason, actor, now, targetUserID)
	}

	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to update kyc status")
		return
	}

	var milestoneAwarded bool
	var milestoneAmount float64
	var milestoneMsg string
	if req.Approve {
		milestoneAwarded, milestoneAmount, milestoneMsg, _ = EvaluateAndAwardSilverReward(r.Context(), targetUserID)
	}

	if PushSvc != nil {
		if req.Approve {
			PushSvc.NotifyUser(targetUserID, push.Payload{
				Title: "KYC Verified",
				Body:  "Your verification details have been approved.",
				Data: map[string]string{
					"action": "kyc_approved",
					"type":   "kyc",
					"status": "approved",
				},
			})
		} else {
			reason := strings.TrimSpace(req.RejectionReason)
			if reason == "" {
				reason = "Please review your document details and resubmit."
			}
			PushSvc.NotifyUser(targetUserID, push.Payload{
				Title: "KYC Verification Update",
				Body:  fmt.Sprintf("Action required: %s", reason),
				Data: map[string]string{
					"action": "kyc_rejected",
					"type":   "kyc",
					"status": "rejected",
					"reason": reason,
				},
			})
		}
	}

	logger.LogAction(actor, "admin_verify_kyc", targetUserID, fmt.Sprintf("Approved: %v, MilestoneAwarded: %v", req.Approve, milestoneAwarded))

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":            "success",
		"user_id":           targetUserID,
		"is_verified":       req.Approve,
		"rejection_reason":  req.RejectionReason,
		"milestone_awarded": milestoneAwarded,
		"milestone_amount":  milestoneAmount,
		"milestone_message": milestoneMsg,
	})
}

// AdminListPayouts lists withdrawal requests with bank account numbers masked by default.
func AdminListPayouts(w http.ResponseWriter, r *http.Request) {
	statusFilter := r.URL.Query().Get("status")
	query := `
		SELECT p.id, p.user_id, u.name, COALESCE(u.email, ''), COALESCE(u.mobile, ''), COALESCE(u.channel_name, ''),
		       p.amount, p.status, COALESCE(p.cf_transfer_id, ''), COALESCE(p.cf_reference_id, ''),
		       COALESCE(p.beneficiary_name, ''), COALESCE(p.bank_account, ''), COALESCE(p.ifsc, ''),
		       COALESCE(p.utr_number, ''), COALESCE(p.failure_reason, ''), COALESCE(p.processed_by, ''),
		       p.created_at, p.updated_at
		FROM payout_requests p
		JOIN users u ON p.user_id = u.id
	`
	var args []interface{}
	if statusFilter != "" && statusFilter != "all" {
		query += " WHERE p.status = ?"
		args = append(args, statusFilter)
	}
	query += " ORDER BY p.created_at DESC"

	rows, err := database.DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to load payout requests")
		return
	}
	defer rows.Close()

	type AdminPayoutItem struct {
		ID              string    `json:"id"`
		UserID          string    `json:"user_id"`
		UserName        string    `json:"user_name"`
		UserEmail       string    `json:"user_email"`
		UserMobile      string    `json:"user_mobile"`
		ChannelName     string    `json:"channel_name"`
		Amount          float64   `json:"amount"`
		Status          string    `json:"status"`
		CFTransferID    string    `json:"cf_transfer_id,omitempty"`
		CFReferenceID   string    `json:"cf_reference_id,omitempty"`
		BeneficiaryName string    `json:"beneficiary_name"`
		BankAccount     string    `json:"bank_account"`
		IFSC            string    `json:"ifsc"`
		UTRNumber       string    `json:"utr_number,omitempty"`
		FailureReason   string    `json:"failure_reason,omitempty"`
		ProcessedBy     string    `json:"processed_by,omitempty"`
		CreatedAt       time.Time `json:"created_at"`
		UpdatedAt       time.Time `json:"updated_at"`
	}

	list := make([]AdminPayoutItem, 0)
	for rows.Next() {
		var item AdminPayoutItem
		var rawAccount string
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.UserName, &item.UserEmail, &item.UserMobile, &item.ChannelName,
			&item.Amount, &item.Status, &item.CFTransferID, &item.CFReferenceID,
			&item.BeneficiaryName, &rawAccount, &item.IFSC,
			&item.UTRNumber, &item.FailureReason, &item.ProcessedBy,
			&item.CreatedAt, &item.UpdatedAt,
		); err == nil {
			plainAccount, _ := kycCrypto.Decrypt(rawAccount)
			item.BankAccount = kycCrypto.MaskBankAccount(plainAccount)
			list = append(list, item)
		}
	}

	jsonResponse(w, http.StatusOK, list)
}

// AdminSettlePayout atomically marks a pending payout processed (after off-platform transfer)
// or rejects and refunds the creator's wallet exactly once.
func AdminSettlePayout(w http.ResponseWriter, r *http.Request) {
	payoutID := chi.URLParam(r, "id")
	var req struct {
		Action    string `json:"action"` // "mark_processed" or "reject"
		UTRNumber string `json:"utr_number"`
		Reason    string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}

	adminClaims := middleware.GetUserFromContext(r)
	actor := "admin"
	if adminClaims != nil && adminClaims.UserID != "" {
		actor = adminClaims.UserID
	}

	tx, txErr := database.DB.BeginTx(r.Context(), nil)
	if txErr != nil {
		jsonError(w, http.StatusInternalServerError, "transaction error")
		return
	}
	defer tx.Rollback()

	var p models.PayoutRequest
	err := tx.QueryRowContext(r.Context(), `
		SELECT id, user_id, amount, status, COALESCE(bank_account, '')
		FROM payout_requests
		WHERE id = ?
	`, payoutID).Scan(&p.ID, &p.UserID, &p.Amount, &p.Status, &p.BankAccount)
	if err != nil {
		jsonError(w, http.StatusNotFound, "payout request not found")
		return
	}

	if p.Status != "pending" && p.Status != "processing" {
		jsonError(w, http.StatusBadRequest, fmt.Sprintf("payout is already in '%s' status", p.Status))
		return
	}

	plainAccount, _ := kycCrypto.Decrypt(p.BankAccount)
	maskedAccount := kycCrypto.MaskBankAccount(plainAccount)
	now := time.Now()

	switch req.Action {
	case "mark_processed":
		utr := strings.TrimSpace(req.UTRNumber)
		if utr == "" {
			utr = fmt.Sprintf("MANUAL%d", now.UnixNano()/1e6)
		}
		res, execErr := tx.ExecContext(r.Context(), `
			UPDATE payout_requests
			SET status = 'processed', utr_number = ?, processed_by = ?, updated_at = ?
			WHERE id = ? AND status IN ('pending', 'processing')
		`, utr, actor, now, payoutID)
		if execErr != nil {
			jsonError(w, http.StatusInternalServerError, "failed to update payout")
			return
		}
		if affected, _ := res.RowsAffected(); affected != 1 {
			jsonError(w, http.StatusConflict, "payout was already processed")
			return
		}
		if err := tx.Commit(); err != nil {
			jsonError(w, http.StatusInternalServerError, "failed to commit payout settlement")
			return
		}

		logger.LogAction(actor, "admin_settle_payout", payoutID, fmt.Sprintf("Settled ₹%.2f with UTR: %s", p.Amount, utr))
		if PushSvc != nil {
			PushSvc.NotifyUser(p.UserID, push.Payload{
				Title: "Bank Payout Settled",
				Body:  fmt.Sprintf("₹%.2f has been transferred to your bank account (%s). Ref: %s", p.Amount, maskedAccount, utr),
				Data: map[string]string{
					"action":    "payout_settled",
					"type":      "payout",
					"payout_id": payoutID,
					"amount":    fmt.Sprintf("%.2f", p.Amount),
					"utr":       utr,
				},
			})
		}

		jsonResponse(w, http.StatusOK, map[string]interface{}{
			"status":     "success",
			"payout_id":  payoutID,
			"utr_number": utr,
			"message":    fmt.Sprintf("Payout of ₹%.2f marked as processed", p.Amount),
		})

	case "reject":
		reason := strings.TrimSpace(req.Reason)
		if reason == "" {
			reason = "Payout request could not be completed"
		}
		res, execErr := tx.ExecContext(r.Context(), `
			UPDATE payout_requests
			SET status = 'failed', failure_reason = ?, processed_by = ?, updated_at = ?
			WHERE id = ? AND status IN ('pending', 'processing')
		`, reason, actor, now, payoutID)
		if execErr != nil {
			jsonError(w, http.StatusInternalServerError, "failed to reject payout")
			return
		}
		if affected, _ := res.RowsAffected(); affected != 1 {
			jsonError(w, http.StatusConflict, "payout was already processed")
			return
		}

		if _, execErr := tx.ExecContext(r.Context(), "UPDATE users SET wallet_amount = wallet_amount + ? WHERE id = ?", p.Amount, p.UserID); execErr != nil {
			jsonError(w, http.StatusInternalServerError, "failed to refund wallet balance")
			return
		}

		var newBalance float64
		if scanErr := tx.QueryRowContext(r.Context(), "SELECT wallet_amount FROM users WHERE id = ?", p.UserID).Scan(&newBalance); scanErr != nil {
			jsonError(w, http.StatusInternalServerError, "failed to load updated wallet balance")
			return
		}

		if _, execErr := tx.ExecContext(r.Context(), `
			INSERT INTO wallet_transactions (id, user_id, amount, type, description, balance_after, created_at)
			VALUES (?, ?, ?, 'credit_refund', ?, ?, ?)
		`, randomID("tx"), p.UserID, p.Amount, fmt.Sprintf("Refund for rejected payout #%s: %s", payoutID, reason), newBalance, now); execErr != nil {
			jsonError(w, http.StatusInternalServerError, "failed to record refund transaction")
			return
		}

		if err := tx.Commit(); err != nil {
			jsonError(w, http.StatusInternalServerError, "failed to commit refund")
			return
		}

		logger.LogAction(actor, "admin_reject_payout", payoutID, fmt.Sprintf("Rejected payout ₹%.2f and refunded user %s", p.Amount, p.UserID))
		if PushSvc != nil {
			PushSvc.NotifyUser(p.UserID, push.Payload{
				Title: "Payout Refunded",
				Body:  fmt.Sprintf("Your payout of ₹%.2f was refunded to your wallet. Reason: %s", p.Amount, reason),
				Data: map[string]string{
					"action":    "payout_refunded",
					"type":      "payout",
					"payout_id": payoutID,
					"amount":    fmt.Sprintf("%.2f", p.Amount),
					"reason":    reason,
				},
			})
		}

		jsonResponse(w, http.StatusOK, map[string]interface{}{
			"status":      "success",
			"payout_id":   payoutID,
			"new_balance": newBalance,
			"message":     fmt.Sprintf("Payout rejected and ₹%.2f refunded to creator wallet", p.Amount),
		})

	default:
		jsonError(w, http.StatusBadRequest, "invalid action, must be 'mark_processed' or 'reject'")
	}
}

// RequestWithdrawal creates a pending manual payout request after atomically
// deducting the creator's wallet. Locked until the creator reaches their first milestone.
func RequestWithdrawal(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	// Gate payout requests strictly behind the creator's first milestone (Silver).
	if !isPayoutUnlocked(r.Context(), claims.UserID) {
		jsonError(w, http.StatusForbidden, "payouts are not available for this account yet")
		return
	}

	var req struct {
		Amount float64 `json:"amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Amount < 500.0 {
		jsonError(w, http.StatusBadRequest, "minimum withdrawal amount is ₹500.00")
		return
	}

	var kyc models.UserKYC
	var rawAccount string
	err := database.DB.QueryRowContext(r.Context(), `
		SELECT bank_account, ifsc_code, bank_name, account_holder, is_verified
		FROM user_kyc
		WHERE user_id = ?
	`, claims.UserID).Scan(&rawAccount, &kyc.IFSCCode, &kyc.BankName, &kyc.AccountHolder, &kyc.IsVerified)
	if err != nil || !kyc.IsVerified {
		jsonError(w, http.StatusForbidden, "your KYC must be verified by admin before requesting bank payouts")
		return
	}

	plainAccount, _ := kycCrypto.Decrypt(rawAccount)
	maskedAccount := kycCrypto.MaskBankAccount(plainAccount)
	encAccount, encErr := kycCrypto.Encrypt(plainAccount)
	if encErr != nil {
		jsonError(w, http.StatusInternalServerError, "failed to protect payout bank details")
		return
	}

	// Atomic deduction inside a single transaction (no external network calls while holding locks).
	tx, err := database.DB.BeginTx(r.Context(), nil)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "transaction error")
		return
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(r.Context(), `
		UPDATE users
		SET wallet_amount = wallet_amount - ?
		WHERE id = ? AND is_active = 1 AND wallet_amount >= ?
	`, req.Amount, claims.UserID, req.Amount)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to update balance")
		return
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		jsonError(w, http.StatusBadRequest, "insufficient wallet balance or inactive account")
		return
	}

	var newBalance float64
	if err := tx.QueryRowContext(r.Context(), "SELECT wallet_amount FROM users WHERE id = ?", claims.UserID).Scan(&newBalance); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to load updated balance")
		return
	}

	payoutID := randomID("pay")
	now := time.Now()
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO wallet_transactions (id, user_id, amount, type, description, balance_after, created_at)
		VALUES (?, ?, ?, 'debit_withdrawal', ?, ?, ?)
	`, randomID("tx"), claims.UserID, req.Amount, fmt.Sprintf("Payout request to %s (%s)", kyc.BankName, maskedAccount), newBalance, now); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to record wallet transaction")
		return
	}

	// Always insert as 'pending' for manual admin approval & off-platform settlement.
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO payout_requests (id, user_id, amount, status, cf_transfer_id, cf_reference_id, beneficiary_name, bank_account, ifsc, created_at, updated_at)
		VALUES (?, ?, ?, 'pending', '', '', ?, ?, ?, ?, ?)
	`, payoutID, claims.UserID, req.Amount, kyc.AccountHolder, encAccount, kyc.IFSCCode, now, now); err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to create payout request")
		return
	}

	if commitErr := tx.Commit(); commitErr != nil {
		jsonError(w, http.StatusInternalServerError, "failed to commit payout request")
		return
	}

	logger.LogAction(claims.UserID, "payout_requested", payoutID, fmt.Sprintf("Requested manual payout ₹%.2f to %s (%s)", req.Amount, kyc.BankName, maskedAccount))
	if PushSvc != nil {
		PushSvc.NotifyAdmins(push.Payload{
			Title: "New Payout Request",
			Body:  fmt.Sprintf("A creator requested a payout of ₹%.2f for manual settlement.", req.Amount),
			Data: map[string]string{
				"screen":    "admin_payouts",
				"payout_id": payoutID,
			},
		}, "payout:"+payoutID)
	}

	jsonResponse(w, http.StatusCreated, map[string]interface{}{
		"status":         "pending",
		"payout_id":      payoutID,
		"message":        fmt.Sprintf("Payout request of ₹%.2f submitted for admin approval.", req.Amount),
		"new_balance":    newBalance,
		"account_holder": kyc.AccountHolder,
	})
}
