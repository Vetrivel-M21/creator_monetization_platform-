package playback

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"

	"github.com/go-chi/chi/v5"
)

// ─────────────────────────────────────────────────────────────────────────────
// Configuration & Playback Token Engine (HMAC-SHA256 Signed & Video-Bound)
// ─────────────────────────────────────────────────────────────────────────────

// IsPlaybackTokenRequired determines whether unauthenticated/tokenless requests are blocked
// Default is false (compatibility mode) to prevent breaking mobile / guest playback.
func IsPlaybackTokenRequired() bool {
	req := strings.ToLower(strings.TrimSpace(os.Getenv("PLAYBACK_TOKEN_REQUIRED")))
	return req == "true" || req == "1" || req == "yes"
}

// GeneratePlaybackToken creates a lightweight, URL-safe HMAC token bound to videoID
func GeneratePlaybackToken(videoID string, duration time.Duration) (string, time.Time) {
	if duration == 0 {
		duration = 4 * time.Hour
	}
	expiresAt := time.Now().Add(duration)
	expUnix := expiresAt.Unix()

	payload := fmt.Sprintf("%s:%d", videoID, expUnix)
	mac := hmac.New(sha256.New, middleware.GetJWTSecret())
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))

	token := fmt.Sprintf("%d_%s", expUnix, sig)
	return token, expiresAt
}

// ValidatePlaybackToken verifies that the token belongs to videoID and has not expired
func ValidatePlaybackToken(tokenStr, videoID string) bool {
	tokenStr = strings.TrimSpace(tokenStr)
	if tokenStr == "" || videoID == "" {
		return false
	}

	parts := strings.SplitN(tokenStr, "_", 2)
	if len(parts) != 2 {
		return false
	}

	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}

	// Expiry check
	if time.Now().Unix() > expUnix {
		return false
	}

	// Verify signature against single source of truth (middleware.GetJWTSecret)
	payload := fmt.Sprintf("%s:%d", videoID, expUnix)
	mac := hmac.New(sha256.New, middleware.GetJWTSecret())
	mac.Write([]byte(payload))
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(parts[1]), []byte(expectedSig))
}

// extractPlaybackToken retrieves the token from query param ?token= or Authorization header
func extractPlaybackToken(r *http.Request) string {
	if token := r.URL.Query().Get("token"); token != "" {
		return strings.TrimSpace(token)
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	return ""
}

func isLocalHost(host string) bool {
	h := strings.ToLower(host)
	if idx := strings.Index(h, ":"); idx != -1 {
		h = h[:idx]
	}
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "backend" || strings.HasSuffix(h, ".local")
}

// GetPublicAPIBaseURL returns the configured public API host or infers from incoming request.
// It ensures public domains (like entertainment.aurapictures.online) ALWAYS use https:// to prevent mixed-content blocks.
func GetPublicAPIBaseURL(r *http.Request) string {
	baseURL := strings.TrimRight(os.Getenv("PUBLIC_API_BASE_URL"), "/")
	if baseURL != "" {
		if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
			return "https://" + baseURL
		}
		if strings.HasPrefix(baseURL, "http://entertainment.aurapictures.online") {
			return strings.Replace(baseURL, "http://", "https://", 1)
		}
		return baseURL
	}

	if r != nil {
		host := r.Header.Get("X-Forwarded-Host")
		if host == "" {
			host = r.Host
		}
		if host != "" {
			if isLocalHost(host) {
				scheme := "http"
				if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
					scheme = proto
				} else if r.TLS != nil {
					scheme = "https"
				}
				return fmt.Sprintf("%s://%s", scheme, host)
			}
			// Public domain (e.g. entertainment.aurapictures.online) - ALWAYS HTTPS!
			return fmt.Sprintf("https://%s", host)
		}
	}

	// Production fallback
	return "https://entertainment.aurapictures.online"
}

// ─────────────────────────────────────────────────────────────────────────────
// Playback Ticket Endpoint
// ─────────────────────────────────────────────────────────────────────────────

var allowedCORSOrigins map[string]bool

// SetAllowedOrigins shares the strict CORS allowlist from main.go with playback endpoints.
func SetAllowedOrigins(origins map[string]bool) {
	allowedCORSOrigins = origins
}

// applyCORS enforces the configured CORS origin allowlist instead of reflecting arbitrary origins.
func applyCORS(w http.ResponseWriter, r *http.Request) {
	origin := ""
	if r != nil {
		origin = strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	}
	if origin != "" {
		allowed := false
		if len(allowedCORSOrigins) > 0 {
			allowed = allowedCORSOrigins[origin]
		} else {
			allowed = origin == "https://entertainment.aurapictures.online" ||
				origin == "http://localhost:5173" || origin == "http://localhost:2085" ||
				origin == "http://127.0.0.1:5173" || origin == "http://127.0.0.1:2085"
		}
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
	}
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Range, Origin, Accept")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD, PATCH")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range")
}

// GetPlaybackTicket handles GET /api/videos/{id}/playback (OptionalAuth; approved videos public, non-approved require owner/admin)
func GetPlaybackTicket(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	if !isValidVideoID(videoID) {
		w.Header().Set("Content-Type", "application/json")
		applyCORS(w, r)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid video id"}`))
		return
	}

	transcodeStatus, ok, code, msg := canAccessVideoByClaims(r, videoID)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		applyCORS(w, r)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": msg})
		return
	}

	token, expiresAt := GeneratePlaybackToken(videoID, 4*time.Hour)
	baseURL := GetPublicAPIBaseURL(r)
	hlsURL := fmt.Sprintf("%s/api/playback/%s/master.m3u8?token=%s", baseURL, videoID, token)

	w.Header().Set("Content-Type", "application/json")
	applyCORS(w, r)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"video_id":         videoID,
		"hls_url":          hlsURL,
		"token":            token,
		"expires_at":       expiresAt.Format(time.RFC3339),
		"transcode_status": transcodeStatus,
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Master & Media HLS Playlist Serving & Absolute Short Rewriting
// ─────────────────────────────────────────────────────────────────────────────

var safeVideoIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{3,64}$`)

func isValidVideoID(videoID string) bool {
	return safeVideoIDRegex.MatchString(videoID)
}

// canAccessVideoByClaims verifies approved-only access for ticket minting.
// Non-approved videos require owner or admin JWT claims (never a playback token).
func canAccessVideoByClaims(r *http.Request, videoID string) (string, bool, int, string) {
	if !isValidVideoID(videoID) {
		return "", false, http.StatusBadRequest, "invalid video id"
	}
	if database.DB == nil {
		if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
			return "", false, http.StatusServiceUnavailable, "database unavailable"
		}
		return "ready", true, http.StatusOK, ""
	}
	var status, ownerID, transcodeStatus string
	err := database.DB.QueryRowContext(r.Context(),
		"SELECT COALESCE(status, ''), COALESCE(user_id, ''), COALESCE(transcode_status, 'ready') FROM videos WHERE id = ?", videoID,
	).Scan(&status, &ownerID, &transcodeStatus)
	if err == sql.ErrNoRows {
		return "", false, http.StatusNotFound, "video not found"
	}
	if err != nil {
		return "", false, http.StatusInternalServerError, "failed to verify video status"
	}
	if status == "approved" {
		return transcodeStatus, true, http.StatusOK, ""
	}
	claims := middleware.GetUserFromContext(r)
	if claims != nil && (claims.Role == "admin" || claims.UserID == ownerID) {
		return transcodeStatus, true, http.StatusOK, ""
	}
	return "", false, http.StatusForbidden, "video is not publicly available"
}

// canAccessVideo enforces approved-only public/guest playback. Pending, rejected,
// or other non-approved videos require the video owner/admin JWT or a valid
// video-bound playback token (minted exclusively by GetPlaybackTicket after auth check).
func canAccessVideo(r *http.Request, videoID string) (bool, bool, int, string) {
	if !isValidVideoID(videoID) {
		return false, false, http.StatusBadRequest, "invalid video id"
	}
	if database.DB == nil {
		if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
			return false, false, http.StatusServiceUnavailable, "database unavailable"
		}
		return true, true, http.StatusOK, ""
	}
	var status, ownerID string
	err := database.DB.QueryRowContext(r.Context(),
		"SELECT COALESCE(status, ''), COALESCE(user_id, '') FROM videos WHERE id = ?", videoID,
	).Scan(&status, &ownerID)
	if err == sql.ErrNoRows {
		return false, false, http.StatusNotFound, "video not found"
	}
	if err != nil {
		return false, false, http.StatusInternalServerError, "failed to verify video status"
	}
	if status == "approved" {
		return true, true, http.StatusOK, ""
	}
	claims := middleware.GetUserFromContext(r)
	if claims != nil && (claims.Role == "admin" || claims.UserID == ownerID) {
		return true, false, http.StatusOK, ""
	}
	if ValidatePlaybackToken(extractPlaybackToken(r), videoID) {
		return true, false, http.StatusOK, ""
	}
	return false, false, http.StatusForbidden, "video is not publicly available"
}

// ServeMasterPlaylist handles GET/HEAD /api/playback/{id}/master.m3u8
func ServeMasterPlaylist(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	if !isValidVideoID(videoID) {
		w.Header().Set("Content-Type", "application/json")
		applyCORS(w, r)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid video id"}`))
		return
	}

	ok, _, code, msg := canAccessVideo(r, videoID)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		applyCORS(w, r)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": msg})
		return
	}

	// 1. Validate playback token (with compatibility fallback)
	token := extractPlaybackToken(r)
	hasValidToken := ValidatePlaybackToken(token, videoID)

	if !hasValidToken {
		if IsPlaybackTokenRequired() {
			w.Header().Set("Content-Type", "application/json")
			applyCORS(w, r)
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error":    "invalid or expired playback token",
				"video_id": videoID,
			})
			return
		}
		// Compatibility mode: generate fresh token so child links in playlist are authenticated
		token, _ = GeneratePlaybackToken(videoID, 4*time.Hour)
	}

	baseURL := GetPublicAPIBaseURL(r)

	// 2. Transcode Gating:
	// A) If HLS master exists on disk -> Playable!
	masterPath := filepath.Join("data", "hls", videoID, "master.m3u8")
	data, err := os.ReadFile(masterPath)
	if err == nil && len(bytes.TrimSpace(data)) > 0 {
		rewritten := rewriteMasterManifest(data, videoID, token, baseURL)
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		applyCORS(w, r)
		_, _ = w.Write(rewritten)
		return
	}

	// B) If only raw master MP4 exists on disk -> Serve progressive MP4 fallback
	rawMasterPath := filepath.Join("data", "masters", videoID+".mp4")
	if _, statErr := os.Stat(rawMasterPath); statErr == nil {
		tokenParam := ""
		if token != "" {
			tokenParam = "?token=" + token
		}
		fallback := fmt.Sprintf(`#EXTM3U
#EXT-X-VERSION:7
#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080
%s/api/playback/%s/master.mp4%s
`, baseURL, videoID, tokenParam)
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		applyCORS(w, r)
		_, _ = w.Write([]byte(fallback))
		return
	}

	// C) Neither HLS nor master MP4 exists on disk: query DB for transcode status
	var transcodeStatus string
	var dbErr error = sql.ErrNoRows
	if database.DB != nil {
		dbErr = database.DB.QueryRowContext(r.Context(),
			"SELECT COALESCE(transcode_status, 'ready') FROM videos WHERE id = ?", videoID,
		).Scan(&transcodeStatus)
	}

	if dbErr == nil {
		if transcodeStatus == "processing" || transcodeStatus == "pending" {
			w.Header().Set("Content-Type", "application/json")
			applyCORS(w, r)
			w.WriteHeader(http.StatusConflict) // 409 Conflict
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error":            "video stream not ready (transcoding in progress)",
				"status":           "processing",
				"transcode_status": transcodeStatus,
				"video_id":         videoID,
			})
			return
		}
		if transcodeStatus == "failed" {
			w.Header().Set("Content-Type", "application/json")
			applyCORS(w, r)
			w.WriteHeader(http.StatusUnprocessableEntity) // 422
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error":            "video transcoding failed",
				"status":           "failed",
				"transcode_status": transcodeStatus,
				"video_id":         videoID,
			})
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	applyCORS(w, r)
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"error":    "video stream not ready or not found",
		"status":   "not_found",
		"video_id": videoID,
	})
}

// ServeSegmentFile handles GET/HEAD /api/playback/{id}/{file}
func ServeSegmentFile(w http.ResponseWriter, r *http.Request) {
	videoID := chi.URLParam(r, "id")
	filename := chi.URLParam(r, "file")

	if !isValidVideoID(videoID) || filename == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid playback path"}`))
		return
	}

	// Security check: prevent directory traversal
	if strings.Contains(filename, "..") || strings.Contains(filename, "/") || strings.Contains(filename, "\\") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid segment filename"}`))
		return
	}

	ok, isApprovedPublic, code, msg := canAccessVideo(r, videoID)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		applyCORS(w, r)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": msg})
		return
	}

	// 1. Validate playback token (with compatibility fallback)
	token := extractPlaybackToken(r)
	hasValidToken := ValidatePlaybackToken(token, videoID)

	if !hasValidToken {
		if IsPlaybackTokenRequired() {
			w.Header().Set("Content-Type", "application/json")
			applyCORS(w, r)
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error":    "invalid or expired playback token",
				"video_id": videoID,
			})
			return
		}
		// Compatibility mode: generate fresh token
		token, _ = GeneratePlaybackToken(videoID, 4*time.Hour)
	}

	// 2. Direct master MP4 fallback support (e.g. /api/playback/{id}/master.mp4?token=...)
	if filename == "master.mp4" {
		masterPath := filepath.Join("data", "masters", videoID+".mp4")
		if _, err := os.Stat(masterPath); err != nil {
			w.Header().Set("Content-Type", "application/json")
			applyCORS(w, r)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"master file not found"}`))
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		if !isApprovedPublic {
			w.Header().Set("Cache-Control", "private, no-store")
		}
		applyCORS(w, r)
		http.ServeFile(w, r, masterPath)
		return
	}

	resolvedFilename := resolveRenditionFilename(videoID, filename)
	targetPath := filepath.Join("data", "hls", videoID, resolvedFilename)
	if _, err := os.Stat(targetPath); err != nil {
		w.Header().Set("Content-Type", "application/json")
		applyCORS(w, r)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"file not found"}`))
		return
	}

	baseURL := GetPublicAPIBaseURL(r)
	ext := strings.ToLower(filepath.Ext(filename))

	// 3. Media Playlist Rewrite (stream_X.m3u8): rewrite segments & EXT-X-MAP, ensure VOD tags
	if ext == ".m3u8" {
		raw, err := os.ReadFile(targetPath)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			applyCORS(w, r)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"failed to read media playlist"}`))
			return
		}

		rewritten := rewriteMediaManifest(raw, videoID, token, baseURL)

		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		applyCORS(w, r)
		_, _ = w.Write(rewritten)
		return
	}

	// 4. Binary Segments & Init Files (.m4s, .mp4, .ts)
	cacheHeader := "private, no-store"
	if isApprovedPublic {
		cacheHeader = "public, max-age=31536000, immutable"
	}
	switch ext {
	case ".m4s":
		w.Header().Set("Content-Type", "video/iso.segment")
		w.Header().Set("Cache-Control", cacheHeader)
	case ".mp4":
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", cacheHeader)
	case ".ts":
		w.Header().Set("Content-Type", "video/mp2t")
		w.Header().Set("Cache-Control", cacheHeader)
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}

	applyCORS(w, r)

	http.ServeFile(w, r, targetPath)
}

// ─────────────────────────────────────────────────────────────────────────────
// Manifest Rewriting Helpers
// ─────────────────────────────────────────────────────────────────────────────

func rewriteMasterManifest(raw []byte, videoID, token, baseURL string) []byte {
	var buf bytes.Buffer
	scanner := bufio.NewScanner(bytes.NewReader(raw))

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			buf.WriteString("\n")
			continue
		}

		// Rewrite variant playlist links (e.g. stream_0.m3u8 -> {baseURL}/api/playback/{id}/stream_0.m3u8?token=...)
		if !strings.HasPrefix(line, "#") && strings.HasSuffix(line, ".m3u8") {
			variantFile := filepath.Base(line)
			if idx := strings.Index(variantFile, "?"); idx != -1 {
				variantFile = variantFile[:idx]
			}
			tokenParam := ""
			if token != "" {
				tokenParam = "?token=" + token
			}
			buf.WriteString(fmt.Sprintf("%s/api/playback/%s/%s%s\n", baseURL, videoID, variantFile, tokenParam))
			continue
		}

		// Rewrite map/initialization URIs inside EXT-X-MAP tags
		if strings.HasPrefix(line, "#EXT-X-MAP:") {
			line = rewriteExtXMapTag(line, videoID, token, baseURL)
		}

		buf.WriteString(line + "\n")
	}

	return buf.Bytes()
}

func rewriteMediaManifest(raw []byte, videoID, token, baseURL string) []byte {
	var buf bytes.Buffer
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	hasPlaylistType := false
	hasEndList := false

	tokenParam := ""
	if token != "" {
		tokenParam = "?token=" + token
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			buf.WriteString("\n")
			continue
		}

		if strings.HasPrefix(line, "#EXT-X-PLAYLIST-TYPE:") {
			hasPlaylistType = true
		}
		if line == "#EXT-X-ENDLIST" {
			hasEndList = true
		}

		// Rewrite EXT-X-MAP tag for initialization segment
		if strings.HasPrefix(line, "#EXT-X-MAP:") {
			line = rewriteExtXMapTag(line, videoID, token, baseURL)
			buf.WriteString(line + "\n")
			continue
		}

		// Rewrite all non-comment media segment lines (.m4s, .ts, .mp4, etc.)
		if !strings.HasPrefix(line, "#") {
			segName := filepath.Base(line)
			if idx := strings.Index(segName, "?"); idx != -1 {
				segName = segName[:idx]
			}
			buf.WriteString(fmt.Sprintf("%s/api/playback/%s/%s%s\n", baseURL, videoID, segName, tokenParam))
			continue
		}

		buf.WriteString(line + "\n")

		// Insert VOD tag after EXT-X-VERSION if missing
		if strings.HasPrefix(line, "#EXT-X-VERSION:") && !hasPlaylistType {
			buf.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
			hasPlaylistType = true
		}
	}

	if !hasPlaylistType {
		buf.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	}
	if !hasEndList {
		buf.WriteString("#EXT-X-ENDLIST\n")
	}

	return buf.Bytes()
}

func rewriteExtXMapTag(line, videoID, token, baseURL string) string {
	start := strings.Index(line, `URI="`)
	if start == -1 {
		return line
	}
	end := strings.Index(line[start+5:], `"`)
	if end == -1 {
		return line
	}
	rawURI := line[start+5 : start+5+end]
	initFile := filepath.Base(rawURI)
	if idx := strings.Index(initFile, "?"); idx != -1 {
		initFile = initFile[:idx]
	}
	tokenParam := ""
	if token != "" {
		tokenParam = "?token=" + token
	}
	newURI := fmt.Sprintf(`%s/api/playback/%s/%s%s`, baseURL, videoID, initFile, tokenParam)
	return line[:start] + fmt.Sprintf(`URI="%s"`, newURI) + line[start+5+end+1:]
}

// resolveRenditionFilename resolves resolution aliases (e.g. "720p.m3u8", "1080p.m3u8", "480p.m3u8", "360p.m3u8")
// to the actual variant stream playlist file (e.g. "stream_0.m3u8") generated for that video ladder.
func resolveRenditionFilename(videoID, filename string) string {
	clean := strings.ToLower(filename)
	if !strings.HasSuffix(clean, ".m3u8") || clean == "master.m3u8" {
		return filename
	}

	// If direct file exists as requested (e.g. "stream_0.m3u8"), return directly
	directPath := filepath.Join("data", "hls", videoID, filename)
	if _, err := os.Stat(directPath); err == nil {
		return filename
	}

	// Extract target height e.g. "720p.m3u8" -> 720
	base := strings.TrimSuffix(clean, ".m3u8")
	base = strings.TrimSuffix(base, "p")
	targetHeight, err := strconv.Atoi(base)
	if err != nil || targetHeight <= 0 {
		return filename
	}

	masterPath := filepath.Join("data", "hls", videoID, "master.m3u8")
	raw, err := os.ReadFile(masterPath)
	if err != nil {
		return filename
	}

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	type streamEntry struct {
		file   string
		height int
	}
	var entries []streamEntry
	var currentHeight int
	resRegex := regexp.MustCompile(`RESOLUTION=\d+x(\d+)`)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#EXT-X-STREAM-INF:") {
			if match := resRegex.FindStringSubmatch(line); len(match) > 1 {
				h, _ := strconv.Atoi(match[1])
				currentHeight = h
			}
		} else if !strings.HasPrefix(line, "#") && strings.HasSuffix(line, ".m3u8") {
			entries = append(entries, streamEntry{file: line, height: currentHeight})
			currentHeight = 0
		}
	}

	if len(entries) == 0 {
		return filename
	}

	// Exact match first
	for _, entry := range entries {
		if entry.height == targetHeight {
			return entry.file
		}
	}

	// Closest height fallback (e.g. 1080p requested -> closest highest available 720p)
	closest := entries[0]
	minDiff := targetHeight - closest.height
	if minDiff < 0 {
		minDiff = -minDiff
	}

	for _, entry := range entries[1:] {
		diff := targetHeight - entry.height
		if diff < 0 {
			diff = -diff
		}
		if diff < minDiff {
			minDiff = diff
			closest = entry
		}
	}

	return closest.file
}
