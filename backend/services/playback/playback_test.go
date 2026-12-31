package playback

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"

	"github.com/go-chi/chi/v5"
	_ "modernc.org/sqlite"
)

func TestPlaybackTokenLifecycle(t *testing.T) {
	videoID := "vid-test-01"

	// 1. Generate valid token
	token, exp := GeneratePlaybackToken(videoID, 1*time.Hour)
	if token == "" {
		t.Fatal("expected non-empty token")
	}
	if exp.Before(time.Now()) {
		t.Fatal("expected future expiry")
	}

	// 2. Validate with correct video ID
	if !ValidatePlaybackToken(token, videoID) {
		t.Fatalf("expected token %s to be valid for %s", token, videoID)
	}

	// 3. Validate with incorrect video ID (binding mismatch)
	if ValidatePlaybackToken(token, "vid-other-99") {
		t.Fatal("expected token to fail for mismatched video ID")
	}

	// 4. Validate empty or malformed token
	if ValidatePlaybackToken("", videoID) {
		t.Fatal("expected empty token to be invalid")
	}
	if ValidatePlaybackToken("malformed_token", videoID) {
		t.Fatal("expected malformed token to be invalid")
	}

	// 5. Expired token check
	expiredToken, _ := GeneratePlaybackToken(videoID, -1*time.Hour)
	if ValidatePlaybackToken(expiredToken, videoID) {
		t.Fatal("expected expired token to be rejected")
	}
}

func TestMasterAndMediaPlaylistRewriting(t *testing.T) {
	videoID := "vid-abr-100"
	token, _ := GeneratePlaybackToken(videoID, 2*time.Hour)
	baseURL := "https://api.example.com"

	// Raw master playlist sample
	rawMaster := []byte(`#EXTM3U
#EXT-X-VERSION:7
#EXT-X-INDEPENDENT-SEGMENTS
#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360
stream_0.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2500000,RESOLUTION=1280x720
stream_1.m3u8
`)

	rewrittenMaster := string(rewriteMasterManifest(rawMaster, videoID, token, baseURL))

	// Verify variant streams have absolute short paths + token
	expectedVariant0 := "https://api.example.com/api/playback/vid-abr-100/stream_0.m3u8?token=" + token
	expectedVariant1 := "https://api.example.com/api/playback/vid-abr-100/stream_1.m3u8?token=" + token
	if !strings.Contains(rewrittenMaster, expectedVariant0) {
		t.Fatalf("master missing expected variant 0:\n%s", rewrittenMaster)
	}
	if !strings.Contains(rewrittenMaster, expectedVariant1) {
		t.Fatalf("master missing expected variant 1:\n%s", rewrittenMaster)
	}

	// Raw media playlist sample
	rawMedia := []byte(`#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:6
#EXT-X-MEDIA-SEQUENCE:0
#EXT-X-MAP:URI="init.mp4"
#EXTINF:6.000000,
stream_0_00000.m4s
#EXTINF:6.000000,
stream_0_00001.m4s
`)

	rewrittenMedia := string(rewriteMediaManifest(rawMedia, videoID, token, baseURL))

	// Verify VOD tags
	if !strings.Contains(rewrittenMedia, "#EXT-X-PLAYLIST-TYPE:VOD") {
		t.Fatalf("media playlist missing VOD tag:\n%s", rewrittenMedia)
	}
	if !strings.Contains(rewrittenMedia, "#EXT-X-ENDLIST") {
		t.Fatalf("media playlist missing ENDLIST tag:\n%s", rewrittenMedia)
	}

	// Verify EXT-X-MAP rewritten with token
	expectedMap := `URI="https://api.example.com/api/playback/vid-abr-100/init.mp4?token=` + token + `"`
	if !strings.Contains(rewrittenMedia, expectedMap) {
		t.Fatalf("media playlist missing rewritten EXT-X-MAP URI:\n%s", rewrittenMedia)
	}

	// Verify segment lines rewritten with short paths + token
	expectedSeg0 := "https://api.example.com/api/playback/vid-abr-100/stream_0_00000.m4s?token=" + token
	expectedSeg1 := "https://api.example.com/api/playback/vid-abr-100/stream_0_00001.m4s?token=" + token
	if !strings.Contains(rewrittenMedia, expectedSeg0) {
		t.Fatalf("media playlist missing rewritten segment 0:\n%s", rewrittenMedia)
	}
	if !strings.Contains(rewrittenMedia, expectedSeg1) {
		t.Fatalf("media playlist missing rewritten segment 1:\n%s", rewrittenMedia)
	}

	// Verify NO S3/presigned URLs exist
	if strings.Contains(rewrittenMedia, "amazonaws.com") || strings.Contains(rewrittenMedia, "X-Amz-Signature") {
		t.Fatal("detected unauthorized presigned S3 URL in media manifest")
	}
}

func TestPlaybackEndpointsAuthGatingStrict(t *testing.T) {
	os.Setenv("PLAYBACK_TOKEN_REQUIRED", "true")
	defer os.Unsetenv("PLAYBACK_TOKEN_REQUIRED")

	videoID := "vid-mock-test"
	token, _ := GeneratePlaybackToken(videoID, 2*time.Hour)

	// Create test HLS files on disk
	hlsDir := filepath.Join("data", "hls", videoID)
	_ = os.MkdirAll(hlsDir, 0755)
	defer os.RemoveAll(filepath.Join("data", "hls", videoID))

	masterPath := filepath.Join(hlsDir, "master.m3u8")
	_ = os.WriteFile(masterPath, []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nstream_0.m3u8\n"), 0644)

	mediaPath := filepath.Join(hlsDir, "stream_0.m3u8")
	_ = os.WriteFile(mediaPath, []byte("#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:6.0,\nstream_0_0.m4s\n#EXT-X-ENDLIST\n"), 0644)

	initPath := filepath.Join(hlsDir, "init.mp4")
	_ = os.WriteFile(initPath, []byte("ftypmp42"), 0644)

	r := chi.NewRouter()
	r.Get("/api/playback/{id}/master.m3u8", ServeMasterPlaylist)
	r.Get("/api/playback/{id}/{file}", ServeSegmentFile)

	// 1. In strict mode: request master without token -> 401 Unauthorized
	req1 := httptest.NewRequest("GET", "/api/playback/"+videoID+"/master.m3u8", nil)
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token in strict mode, got %d", w1.Code)
	}

	// 2. In strict mode: request master with wrong token -> 401 Unauthorized
	req2 := httptest.NewRequest("GET", "/api/playback/"+videoID+"/master.m3u8?token=invalid_dummy_token", nil)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with invalid token, got %d", w2.Code)
	}

	// 3. Request master with valid token -> 200 OK
	req3 := httptest.NewRequest("GET", "/api/playback/"+videoID+"/master.m3u8?token="+token, nil)
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d (body: %s)", w3.Code, w3.Body.String())
	}
	if !strings.Contains(w3.Body.String(), "stream_0.m3u8?token="+token) {
		t.Fatalf("master response does not propagate token to variants: %s", w3.Body.String())
	}

	// 4. Request media playlist with valid token -> 200 OK
	req4 := httptest.NewRequest("GET", "/api/playback/"+videoID+"/stream_0.m3u8?token="+token, nil)
	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, req4)
	if w4.Code != http.StatusOK {
		t.Fatalf("expected 200 for media playlist, got %d", w4.Code)
	}
	if !strings.Contains(w4.Body.String(), "init.mp4?token="+token) {
		t.Fatalf("media playlist does not rewrite init.mp4 with token: %s", w4.Body.String())
	}

	// 5. Request segment file with valid token -> 200 OK
	req5 := httptest.NewRequest("GET", "/api/playback/"+videoID+"/init.mp4?token="+token, nil)
	w5 := httptest.NewRecorder()
	r.ServeHTTP(w5, req5)
	if w5.Code != http.StatusOK {
		t.Fatalf("expected 200 for init.mp4, got %d", w5.Code)
	}
	if w5.Body.String() != "ftypmp42" {
		t.Fatalf("unexpected segment payload: %s", w5.Body.String())
	}
}

func TestPlaybackCompatibilityMode(t *testing.T) {
	os.Setenv("PLAYBACK_TOKEN_REQUIRED", "false")
	defer os.Unsetenv("PLAYBACK_TOKEN_REQUIRED")

	videoID := "vid-compat-test"
	hlsDir := filepath.Join("data", "hls", videoID)
	_ = os.MkdirAll(hlsDir, 0755)
	defer os.RemoveAll(filepath.Join("data", "hls", videoID))

	masterPath := filepath.Join(hlsDir, "master.m3u8")
	_ = os.WriteFile(masterPath, []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nstream_0.m3u8\n"), 0644)

	r := chi.NewRouter()
	r.Get("/api/playback/{id}/master.m3u8", ServeMasterPlaylist)

	// In compatibility mode (default), tokenless request succeeds with 200 and auto-generates token for child segments!
	req := httptest.NewRequest("GET", "/api/playback/"+videoID+"/master.m3u8", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 in compatibility mode, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "stream_0.m3u8?token=") {
		t.Fatalf("expected auto-generated token in variant links, got %s", w.Body.String())
	}
}

func TestApplyCORS(t *testing.T) {
	// 1. With Origin header: must echo Origin and allow credentials
	reqWithOrigin := httptest.NewRequest("GET", "/api/playback/vid-test/master.m3u8", nil)
	reqWithOrigin.Header.Set("Origin", "https://entertainment.aurapictures.online")
	w1 := httptest.NewRecorder()
	applyCORS(w1, reqWithOrigin)

	originHeader := w1.Header().Get("Access-Control-Allow-Origin")
	credHeader := w1.Header().Get("Access-Control-Allow-Credentials")
	if originHeader != "https://entertainment.aurapictures.online" {
		t.Fatalf("expected origin https://entertainment.aurapictures.online, got %s", originHeader)
	}
	if credHeader != "true" {
		t.Fatalf("expected credentials true, got %s", credHeader)
	}

	// 2. Disallowed Origin header: must NOT echo origin or allow credentials
	reqEvil := httptest.NewRequest("GET", "/api/playback/vid-test/master.m3u8", nil)
	reqEvil.Header.Set("Origin", "https://evil.example")
	wEvil := httptest.NewRecorder()
	applyCORS(wEvil, reqEvil)
	if wEvil.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disallowed origin must not receive Access-Control-Allow-Origin, got %s", wEvil.Header().Get("Access-Control-Allow-Origin"))
	}
	if wEvil.Header().Get("Access-Control-Allow-Credentials") == "true" {
		t.Fatalf("disallowed origin must not receive Access-Control-Allow-Credentials")
	}

	// 3. Without Origin header: no CORS allow-origin or credentials header emitted
	reqNoOrigin := httptest.NewRequest("GET", "/api/playback/vid-test/master.m3u8", nil)
	w2 := httptest.NewRecorder()
	applyCORS(w2, reqNoOrigin)

	originHeader2 := w2.Header().Get("Access-Control-Allow-Origin")
	credHeader2 := w2.Header().Get("Access-Control-Allow-Credentials")
	if originHeader2 != "" {
		t.Fatalf("expected empty Access-Control-Allow-Origin without Origin header, got %s", originHeader2)
	}
	if credHeader2 == "true" {
		t.Fatalf("Access-Control-Allow-Credentials must not be true without Origin header")
	}
}

func TestNonApprovedVideoTicketAndTokenAccess(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-with-at-least-32-characters-123456")
	t.Setenv("PLAYBACK_TOKEN_REQUIRED", "false")

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE videos (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			status TEXT NOT NULL,
			transcode_status TEXT NOT NULL
		);
		INSERT INTO videos (id, user_id, status, transcode_status) VALUES
			('vid-pending-1', 'owner-1', 'pending', 'ready'),
			('vid-pending-2', 'owner-2', 'pending', 'ready'),
			('vid-approved-1', 'owner-1', 'approved', 'ready');
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}

	prevDB := database.DB
	database.DB = db
	defer func() { database.DB = prevDB }()

	hlsDir := filepath.Join("data", "hls", "vid-pending-1")
	approvedDir := filepath.Join("data", "hls", "vid-approved-1")
	_ = os.MkdirAll(hlsDir, 0755)
	_ = os.MkdirAll(approvedDir, 0755)
	defer os.RemoveAll(hlsDir)
	defer os.RemoveAll(approvedDir)

	_ = os.WriteFile(filepath.Join(hlsDir, "master.m3u8"), []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nstream_0.m3u8\n"), 0644)
	_ = os.WriteFile(filepath.Join(hlsDir, "stream_0.m3u8"), []byte("#EXTM3U\n#EXT-X-ENDLIST\n"), 0644)
	_ = os.WriteFile(filepath.Join(approvedDir, "master.m3u8"), []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nstream_0.m3u8\n"), 0644)

	r := chi.NewRouter()
	r.With(middleware.OptionalAuth).Get("/api/videos/{id}/playback", GetPlaybackTicket)
	r.With(middleware.OptionalAuth).Get("/api/playback/{id}/master.m3u8", ServeMasterPlaylist)
	r.With(middleware.OptionalAuth).Get("/api/playback/{id}/{file}", ServeSegmentFile)

	ownerJWT, _ := middleware.GenerateToken(&models.User{ID: "owner-1", Email: "owner1@test.local", Role: models.UserRole("creator")})
	otherJWT, _ := middleware.GenerateToken(&models.User{ID: "other-9", Email: "other@test.local", Role: models.UserRole("creator")})
	adminJWT, _ := middleware.GenerateToken(&models.User{ID: "admin-1", Email: "admin@test.local", Role: models.UserRole("admin")})

	// 1. Guest & non-owner cannot mint ticket or read pending video
	for _, tc := range []struct {
		name string
		jwt  string
	}{
		{"guest", ""},
		{"other", otherJWT},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/videos/vid-pending-1/playback", nil)
		if tc.jwt != "" {
			req.Header.Set("Authorization", "Bearer "+tc.jwt)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s ticket on pending video: expected 403, got %d (%s)", tc.name, w.Code, w.Body.String())
		}

		mReq := httptest.NewRequest(http.MethodGet, "/api/playback/vid-pending-1/master.m3u8", nil)
		if tc.jwt != "" {
			mReq.Header.Set("Authorization", "Bearer "+tc.jwt)
		}
		mw := httptest.NewRecorder()
		r.ServeHTTP(mw, mReq)
		if mw.Code != http.StatusForbidden {
			t.Fatalf("%s master on pending video: expected 403, got %d", tc.name, mw.Code)
		}
	}

	// 2. Owner can mint ticket and stream master + child playlist using video-bound ?token= without Authorization header
	ownerReq := httptest.NewRequest(http.MethodGet, "/api/videos/vid-pending-1/playback", nil)
	ownerReq.Header.Set("Authorization", "Bearer "+ownerJWT)
	ownerW := httptest.NewRecorder()
	r.ServeHTTP(ownerW, ownerReq)
	if ownerW.Code != http.StatusOK {
		t.Fatalf("owner ticket expected 200, got %d (%s)", ownerW.Code, ownerW.Body.String())
	}
	var ticketResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(ownerW.Body.Bytes(), &ticketResp); err != nil || ticketResp.Token == "" {
		t.Fatalf("invalid ticket response: %s", ownerW.Body.String())
	}

	// Play master.m3u8 with ?token= only (simulating native player child requests)
	tokMasterReq := httptest.NewRequest(http.MethodGet, "/api/playback/vid-pending-1/master.m3u8?token="+ticketResp.Token, nil)
	tokMasterW := httptest.NewRecorder()
	r.ServeHTTP(tokMasterW, tokMasterReq)
	if tokMasterW.Code != http.StatusOK {
		t.Fatalf("master with owner-minted token expected 200, got %d (%s)", tokMasterW.Code, tokMasterW.Body.String())
	}
	if !strings.Contains(tokMasterW.Body.String(), "stream_0.m3u8?token="+ticketResp.Token) {
		t.Fatalf("master missing token propagation: %s", tokMasterW.Body.String())
	}

	// Play child stream_0.m3u8 with ?token= only
	tokChildReq := httptest.NewRequest(http.MethodGet, "/api/playback/vid-pending-1/stream_0.m3u8?token="+ticketResp.Token, nil)
	tokChildW := httptest.NewRecorder()
	r.ServeHTTP(tokChildW, tokChildReq)
	if tokChildW.Code != http.StatusOK {
		t.Fatalf("child playlist with owner-minted token expected 200, got %d (%s)", tokChildW.Code, tokChildW.Body.String())
	}

	// Cross-video token reuse must be denied
	crossReq := httptest.NewRequest(http.MethodGet, "/api/playback/vid-pending-2/master.m3u8?token="+ticketResp.Token, nil)
	crossW := httptest.NewRecorder()
	r.ServeHTTP(crossW, crossReq)
	if crossW.Code != http.StatusForbidden {
		t.Fatalf("cross-video token reuse expected 403, got %d", crossW.Code)
	}

	// 3. Admin can mint ticket on pending video
	adminReq := httptest.NewRequest(http.MethodGet, "/api/videos/vid-pending-1/playback", nil)
	adminReq.Header.Set("Authorization", "Bearer "+adminJWT)
	adminW := httptest.NewRecorder()
	r.ServeHTTP(adminW, adminReq)
	if adminW.Code != http.StatusOK {
		t.Fatalf("admin ticket expected 200, got %d (%s)", adminW.Code, adminW.Body.String())
	}

	// 4. Guest can access approved video without JWT or token
	appReq := httptest.NewRequest(http.MethodGet, "/api/playback/vid-approved-1/master.m3u8", nil)
	appW := httptest.NewRecorder()
	r.ServeHTTP(appW, appReq)
	if appW.Code != http.StatusOK {
		t.Fatalf("approved master for guest expected 200, got %d (%s)", appW.Code, appW.Body.String())
	}
}
