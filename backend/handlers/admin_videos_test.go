package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"creator-monetization-backend/database"

	_ "modernc.org/sqlite"
)

func TestAdminListVideosIncludesChannelAndKYCFields(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-with-at-least-32-characters-123456")

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			email TEXT,
			name TEXT NOT NULL,
			channel_name TEXT,
			channel_logo TEXT,
			account_status TEXT DEFAULT 'active'
		);
		CREATE TABLE user_kyc (
			user_id TEXT PRIMARY KEY,
			is_verified INTEGER DEFAULT 0
		);
		CREATE TABLE videos (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			creator_name TEXT NOT NULL,
			creator_tier TEXT DEFAULT 'silver',
			title TEXT NOT NULL,
			description TEXT,
			category TEXT DEFAULT 'self',
			video_type TEXT DEFAULT 'landscape',
			duration_minutes REAL DEFAULT 2.0,
			video_url TEXT,
			hls_url TEXT,
			thumbnail_url TEXT,
			status TEXT DEFAULT 'pending_review',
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
		INSERT INTO users (id, email, name, channel_name, channel_logo, account_status) VALUES
			('u-1', 'tech@aura.test', 'Ravi', 'Tech Tamil', '/uploads/logo.png', 'active'),
			('u-2', 'food@aura.test', 'Anu', '', '', 'suspended');
		INSERT INTO user_kyc (user_id, is_verified) VALUES ('u-1', 1);
		INSERT INTO videos (id, user_id, creator_name, creator_tier, title, description, video_type, thumbnail_url, status, transcode_status, reject_reason) VALUES
			('v-1', 'u-1', 'Ravi', 'gold', 'Review Short', NULL, 'short', NULL, 'rejected', 'ready', 'Copyright'),
			('v-2', 'u-2', 'Anu', 'silver', 'Cooking Video', 'Step by step', 'landscape', '', 'pending_review', 'processing', NULL);
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}

	prevDB := database.DB
	database.DB = db
	defer func() { database.DB = prevDB }()

	req := httptest.NewRequest(http.MethodGet, "/api/admin/videos", nil)
	w := httptest.NewRecorder()
	AdminListVideos(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
	}

	var got []AdminVideoItem
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 videos (NULL columns must not be dropped), got %d", len(got))
	}

	byID := map[string]AdminVideoItem{}
	for _, item := range got {
		byID[item.ID] = item
	}

	v1 := byID["v-1"]
	if v1.ChannelName != "Tech Tamil" || v1.ChannelLogo != "/uploads/logo.png" || v1.CreatorEmail != "tech@aura.test" {
		t.Fatalf("unexpected v1 channel info: %+v", v1)
	}
	if !v1.IsKYCVerified || v1.RejectReason != "Copyright" || v1.VideoType != "short" {
		t.Fatalf("unexpected v1 moderation fields: %+v", v1)
	}

	v2 := byID["v-2"]
	if v2.ChannelName != "Anu" || v2.AccountStatus != "suspended" || v2.IsKYCVerified || v2.TranscodeStatus != "processing" {
		t.Fatalf("unexpected v2 fallback/status fields: %+v", v2)
	}
}
