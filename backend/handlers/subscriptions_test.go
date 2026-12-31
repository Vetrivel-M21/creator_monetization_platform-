package handlers

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"

	"github.com/go-chi/chi/v5"
	_ "modernc.org/sqlite"
)

func TestSubscriptionsAndCommentsAuthFlow(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-with-at-least-32-characters-123456")

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			channel_name TEXT,
			channel_logo TEXT,
			role TEXT DEFAULT 'user',
			tier TEXT DEFAULT 'silver',
			is_active INTEGER DEFAULT 1,
			account_status TEXT DEFAULT 'active'
		);
		CREATE TABLE videos (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			creator_name TEXT NOT NULL,
			creator_tier TEXT DEFAULT 'silver',
			title TEXT NOT NULL,
			description TEXT DEFAULT '',
			category TEXT DEFAULT 'self',
			video_type TEXT DEFAULT 'landscape',
			duration_minutes REAL DEFAULT 2.0,
			video_url TEXT DEFAULT '',
			hls_url TEXT DEFAULT '',
			thumbnail_url TEXT DEFAULT '',
			status TEXT DEFAULT 'approved',
			transcode_status TEXT DEFAULT 'ready',
			views_count INTEGER DEFAULT 0,
			likes_count INTEGER DEFAULT 0,
			shares_count INTEGER DEFAULT 0,
			comments_count INTEGER DEFAULT 0,
			total_watch_mins REAL DEFAULT 0,
			total_earned REAL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE video_comments (
			id TEXT PRIMARY KEY,
			video_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			user_name TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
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
		INSERT INTO users (id, name, channel_name, tier) VALUES
			('u-viewer', 'Viewer One', 'Viewer Channel', 'silver'),
			('u-creator', 'Creator One', 'Creator Studio', 'gold');
		INSERT INTO videos (id, user_id, creator_name, title, status, transcode_status) VALUES
			('vid-1', 'u-creator', 'Creator One', 'Approved Video', 'approved', 'ready'),
			('vid-2', 'u-creator', 'Creator One', 'Pending Video', 'pending', 'ready');
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}

	prevDB := database.DB
	database.DB = db
	defer func() { database.DB = prevDB }()

	viewerJWT, _ := middleware.GenerateToken(&models.User{ID: "u-viewer", Email: "viewer@test.local", Role: models.RoleUser})

	r := chi.NewRouter()
	r.With(middleware.RequireAuth).Post("/api/creators/{id}/subscribe", ToggleSubscribe)
	r.With(middleware.RequireAuth).Get("/api/subscriptions", ListSubscriptions)
	r.With(middleware.RequireAuth).Post("/api/videos/{id}/comments", CreateComment)

	// 1. Self-subscribe rejected
	selfReq := httptest.NewRequest(http.MethodPost, "/api/creators/u-viewer/subscribe", nil)
	selfReq.Header.Set("Authorization", "Bearer "+viewerJWT)
	selfW := httptest.NewRecorder()
	r.ServeHTTP(selfW, selfReq)
	if selfW.Code != http.StatusBadRequest {
		t.Fatalf("self-subscribe expected 400, got %d (%s)", selfW.Code, selfW.Body.String())
	}

	// 2. Subscribe creator -> 200, subscribed: true, subscribers_count: 1
	subReq := httptest.NewRequest(http.MethodPost, "/api/creators/u-creator/subscribe", nil)
	subReq.Header.Set("Authorization", "Bearer "+viewerJWT)
	subW := httptest.NewRecorder()
	r.ServeHTTP(subW, subReq)
	if subW.Code != http.StatusOK {
		t.Fatalf("subscribe expected 200, got %d (%s)", subW.Code, subW.Body.String())
	}
	var subResp struct {
		Subscribed       bool `json:"subscribed"`
		SubscribersCount int  `json:"subscribers_count"`
	}
	_ = json.Unmarshal(subW.Body.Bytes(), &subResp)
	if !subResp.Subscribed || subResp.SubscribersCount != 1 {
		t.Fatalf("unexpected subscribe response: %+v", subResp)
	}

	// 3. ListSubscriptions returns creator + approved video only (not pending vid-2)
	listReq := httptest.NewRequest(http.MethodGet, "/api/subscriptions", nil)
	listReq.Header.Set("Authorization", "Bearer "+viewerJWT)
	listW := httptest.NewRecorder()
	r.ServeHTTP(listW, listReq)
	if listW.Code != http.StatusOK {
		t.Fatalf("list subscriptions expected 200, got %d (%s)", listW.Code, listW.Body.String())
	}
	var listResp struct {
		CreatorIDs []string       `json:"creator_ids"`
		Videos     []models.Video `json:"videos"`
	}
	if err := json.Unmarshal(listW.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list subscriptions: %v", err)
	}
	if len(listResp.CreatorIDs) != 1 || listResp.CreatorIDs[0] != "u-creator" {
		t.Fatalf("unexpected creator_ids: %+v", listResp.CreatorIDs)
	}
	if len(listResp.Videos) != 1 || listResp.Videos[0].ID != "vid-1" {
		t.Fatalf("expected only approved vid-1 in subscriptions feed, got: %+v", listResp.Videos)
	}

	// 4. CreateComment binds user_id & user_name from JWT/DB (ignores spoofed user_id)
	cmtBody := bytes.NewBufferString(`{"user_id":"spoofed-admin","user_name":"Fake Admin","content":"Awesome tutorial!"}`)
	cmtReq := httptest.NewRequest(http.MethodPost, "/api/videos/vid-1/comments", cmtBody)
	cmtReq.Header.Set("Authorization", "Bearer "+viewerJWT)
	cmtW := httptest.NewRecorder()
	r.ServeHTTP(cmtW, cmtReq)
	if cmtW.Code != http.StatusCreated {
		t.Fatalf("comment expected 201, got %d (%s)", cmtW.Code, cmtW.Body.String())
	}
	var cmtResp models.VideoComment
	_ = json.Unmarshal(cmtW.Body.Bytes(), &cmtResp)
	if cmtResp.UserID != "u-viewer" || cmtResp.UserName != "Viewer One" {
		t.Fatalf("comment did not bind authenticated user: %+v", cmtResp)
	}

	// 5. Unsubscribe creator -> 200, subscribed: false, subscribers_count: 0
	unsubReq := httptest.NewRequest(http.MethodPost, "/api/creators/u-creator/subscribe", bytes.NewBufferString(`{"unsubscribe":true}`))
	unsubReq.Header.Set("Authorization", "Bearer "+viewerJWT)
	unsubW := httptest.NewRecorder()
	r.ServeHTTP(unsubW, unsubReq)
	if unsubW.Code != http.StatusOK {
		t.Fatalf("unsubscribe expected 200, got %d", unsubW.Code)
	}
	_ = json.Unmarshal(unsubW.Body.Bytes(), &subResp)
	if subResp.Subscribed || subResp.SubscribersCount != 0 {
		t.Fatalf("unexpected unsubscribe response: %+v", subResp)
	}
}

