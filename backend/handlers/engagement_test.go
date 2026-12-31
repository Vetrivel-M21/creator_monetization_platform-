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

func TestLikesAvatarsAndSharesFlow(t *testing.T) {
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
			description TEXT,
			category TEXT DEFAULT 'self',
			video_type TEXT DEFAULT 'landscape',
			duration_minutes REAL DEFAULT 2.0,
			video_url TEXT,
			hls_url TEXT,
			thumbnail_url TEXT,
			status TEXT DEFAULT 'approved',
			transcode_status TEXT DEFAULT 'ready',
			views_count INTEGER DEFAULT 0,
			likes_count INTEGER DEFAULT 5,
			shares_count INTEGER DEFAULT 2,
			comments_count INTEGER DEFAULT 1,
			total_watch_mins REAL DEFAULT 0,
			total_earned REAL DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE video_likes (
			id TEXT PRIMARY KEY,
			video_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (video_id, user_id)
		);
		CREATE TABLE video_comments (
			id TEXT PRIMARY KEY,
			video_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			user_name TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO users (id, name, channel_name, channel_logo) VALUES
			('u-creator', 'Creator', 'Aura Studio', '/logos/creator.png'),
			('u-viewer', 'Viewer', 'Viewer Ch', '/logos/viewer.png'),
			('u-other', 'Other', '', '');
		INSERT INTO videos (id, user_id, creator_name, title, status, likes_count, shares_count) VALUES
			('vid-1', 'u-creator', 'Creator', 'Test Video', 'approved', 5, 2);
		INSERT INTO video_comments (id, video_id, user_id, user_name, content) VALUES
			('c-1', 'vid-1', 'u-viewer', 'Viewer', 'Nice!');
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}

	prevDB := database.DB
	database.DB = db
	defer func() { database.DB = prevDB }()

	r := chi.NewRouter()
	r.With(middleware.OptionalAuth).Get("/api/videos", ListVideos)
	r.With(middleware.RequireAuth).Post("/api/videos/{id}/like", LikeVideo)
	r.Post("/api/videos/{id}/share", ShareVideo)
	r.Get("/api/videos/{id}/comments", ListComments)

	viewerJWT, _ := middleware.GenerateToken(&models.User{ID: "u-viewer", Email: "v@aura.test", Role: models.RoleUser})
	otherJWT, _ := middleware.GenerateToken(&models.User{ID: "u-other", Email: "o@aura.test", Role: models.RoleUser})

	// 1. Unauthenticated like rejected -> 401
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/videos/vid-1/like", bytes.NewBufferString(`{"unlike":false}`))
	unauthW := httptest.NewRecorder()
	r.ServeHTTP(unauthW, unauthReq)
	if unauthW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth like, got %d", unauthW.Code)
	}

	// 2. Viewer likes twice -> count goes 5 -> 6 (not 7!)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/videos/vid-1/like", bytes.NewBufferString(`{"unlike":false}`))
		req.Header.Set("Authorization", "Bearer "+viewerJWT)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("like %d expected 200, got %d (%s)", i, w.Code, w.Body.String())
		}
		var resp struct {
			Liked      bool  `json:"liked"`
			LikesCount int64 `json:"likes_count"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if !resp.Liked || resp.LikesCount != 6 {
			t.Fatalf("like %d unexpected resp: %+v", i, resp)
		}
	}

	// 3. ListVideos returns channel_logo, channel_name, and user-specific is_liked
	listReq := httptest.NewRequest(http.MethodGet, "/api/videos", nil)
	listReq.Header.Set("Authorization", "Bearer "+viewerJWT)
	listW := httptest.NewRecorder()
	r.ServeHTTP(listW, listReq)
	var viewerVideos []models.Video
	_ = json.Unmarshal(listW.Body.Bytes(), &viewerVideos)
	if len(viewerVideos) != 1 || !viewerVideos[0].IsLiked || viewerVideos[0].ChannelLogo != "/logos/creator.png" || viewerVideos[0].ChannelName != "Aura Studio" {
		t.Fatalf("unexpected viewer videos: %+v", viewerVideos)
	}

	otherReq := httptest.NewRequest(http.MethodGet, "/api/videos", nil)
	otherReq.Header.Set("Authorization", "Bearer "+otherJWT)
	otherW := httptest.NewRecorder()
	r.ServeHTTP(otherW, otherReq)
	var otherVideos []models.Video
	_ = json.Unmarshal(otherW.Body.Bytes(), &otherVideos)
	if len(otherVideos) != 1 || otherVideos[0].IsLiked {
		t.Fatalf("expected is_liked=false for other user, got %+v", otherVideos)
	}

	// 4. Unlike twice -> count goes 6 -> 5 (not 4!)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/videos/vid-1/like", bytes.NewBufferString(`{"unlike":true}`))
		req.Header.Set("Authorization", "Bearer "+viewerJWT)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var resp struct {
			Liked      bool  `json:"liked"`
			LikesCount int64 `json:"likes_count"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp.Liked || resp.LikesCount != 5 {
			t.Fatalf("unlike %d unexpected resp: %+v", i, resp)
		}
	}

	// 5. Share returns 404 for unknown video and incremented count for valid video
	badShare := httptest.NewRequest(http.MethodPost, "/api/videos/missing/share", nil)
	badShareW := httptest.NewRecorder()
	r.ServeHTTP(badShareW, badShare)
	if badShareW.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing video share, got %d", badShareW.Code)
	}
	shareReq := httptest.NewRequest(http.MethodPost, "/api/videos/vid-1/share", nil)
	shareW := httptest.NewRecorder()
	r.ServeHTTP(shareW, shareReq)
	var shareResp struct {
		SharesCount int64 `json:"shares_count"`
	}
	_ = json.Unmarshal(shareW.Body.Bytes(), &shareResp)
	if shareW.Code != http.StatusOK || shareResp.SharesCount != 3 {
		t.Fatalf("unexpected share response: %d %+v", shareW.Code, shareResp)
	}

	// 6. ListComments returns user_avatar
	cReq := httptest.NewRequest(http.MethodGet, "/api/videos/vid-1/comments", nil)
	cW := httptest.NewRecorder()
	r.ServeHTTP(cW, cReq)
	var comments []models.VideoComment
	_ = json.Unmarshal(cW.Body.Bytes(), &comments)
	if len(comments) != 1 || comments[0].UserAvatar != "/logos/viewer.png" {
		t.Fatalf("unexpected comment avatar: %+v", comments)
	}
}

