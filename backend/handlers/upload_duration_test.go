package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"
	"creator-monetization-backend/services/transcode"

	_ "modernc.org/sqlite"
)

func TestUploadVideoUsesProbedDurationAndIgnoresManualSpoof(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-with-at-least-32-characters-123456")

	tmpDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir tmpdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			role TEXT DEFAULT 'user',
			tier TEXT DEFAULT 'silver',
			is_active INTEGER DEFAULT 1,
			account_status TEXT DEFAULT 'active'
		);
		CREATE TABLE categories (
			id TEXT PRIMARY KEY,
			slug TEXT NOT NULL
		);
		CREATE TABLE videos (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			creator_name TEXT NOT NULL,
			creator_tier TEXT DEFAULT 'silver',
			title TEXT NOT NULL,
			description TEXT,
			category TEXT,
			video_type TEXT,
			duration_minutes REAL,
			video_url TEXT,
			hls_url TEXT,
			hls_path TEXT,
			master_path TEXT,
			thumbnail_url TEXT,
			status TEXT,
			transcode_status TEXT,
			views_count INTEGER,
			likes_count INTEGER,
			shares_count INTEGER,
			comments_count INTEGER,
			total_watch_mins REAL,
			total_earned REAL,
			created_at DATETIME,
			updated_at DATETIME
		);
		INSERT INTO users (id, name, tier, is_active) VALUES ('u-1', 'Tester', 'silver', 1);
		INSERT INTO categories (id, slug) VALUES ('c-1', 'promotion');
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}

	prevDB := database.DB
	database.DB = db
	defer func() { database.DB = prevDB }()

	prevProbe := probeVideoFunc
	prevThumb := extractThumbnailFunc
	probeVideoFunc = func(ctx context.Context, filePath string) (transcode.VideoMetadata, error) {
		// Simulate a 45-second vertical Short
		return transcode.VideoMetadata{Width: 1080, Height: 1920, Duration: 45.0, FPS: 30}, nil
	}
	extractThumbnailFunc = func(ctx context.Context, videoPath, outPath string) error {
		return nil
	}
	defer func() {
		probeVideoFunc = prevProbe
		extractThumbnailFunc = prevThumb
	}()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("title", "Short Clip Test")
	_ = mw.WriteField("category", "promotion")
	// Attempt to spoof a 30-minute video bucket
	_ = mw.WriteField("duration_bucket", "30m")
	_ = mw.WriteField("duration_minutes", "30")
	fw, _ := mw.CreateFormFile("video", "short.mp4")
	_, _ = fw.Write([]byte("fake-mp4-bytes"))
	_ = mw.Close()

	token, _ := middleware.GenerateToken(&models.User{ID: "u-1", Email: "t@aura.test", Role: models.RoleUser})
	req := httptest.NewRequest(http.MethodPost, "/api/videos/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	handler := middleware.RequireAuth(http.HandlerFunc(UploadVideo))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", w.Code, w.Body.String())
	}

	var resp struct {
		Video models.Video `json:"video"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if math.Abs(resp.Video.DurationMinutes-0.75) > 0.001 {
		t.Fatalf("expected probed duration 0.75 min (45s), got %f (spoof leaked!)", resp.Video.DurationMinutes)
	}
	if resp.Video.VideoType != "short" {
		t.Fatalf("expected auto-detected video_type 'short' for 1080x1920, got %q", resp.Video.VideoType)
	}
}

