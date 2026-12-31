package handlers

import (
	"errors"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"
	"creator-monetization-backend/services/push"
	"creator-monetization-backend/services/transcode"
)

// probeVideoFunc allows tests to stub ffprobe while production uses transcode.ProbeVideo.
var probeVideoFunc = transcode.ProbeVideo

// extractThumbnailFunc allows tests to stub FFmpeg thumbnail extraction.
var extractThumbnailFunc = transcode.ExtractThumbnailFrame

// UploadVideo handles multipart video uploads, probes metadata, and queues CMAF ABR transcoding.
func UploadVideo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	// Verify creator account is active before reading/storing up to 1 GB on disk.
	var creatorName string
	var creatorTier models.CreatorTier
	var isActive bool
	err := database.DB.QueryRowContext(r.Context(), "SELECT name, tier, is_active FROM users WHERE id = ?", claims.UserID).Scan(&creatorName, &creatorTier, &isActive)
	if err != nil || !isActive {
		jsonError(w, http.StatusForbidden, "creator account is invalid or deactivated")
		return
	}

	// Allow up to 1GB video upload without running out of RAM
	r.Body = http.MaxBytesReader(w, r.Body, 1024<<20)

	// Keep up to 32MB in RAM, overflow streams seamlessly to temporary disk files
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		jsonError(w, http.StatusBadRequest, "failed to parse multipart upload")
		return
	}

	title := strings.TrimSpace(r.FormValue("title"))
	if len(title) < 3 || len(title) > 120 {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"title must be between 3 and 120 characters"}`))
		return
	}

	categoryStr := strings.TrimSpace(r.FormValue("category"))
	if categoryStr == "" {
		categoryStr = string(models.CatPromotion)
	} else {
		var catSlug string
		err := database.DB.QueryRowContext(r.Context(), "SELECT slug FROM categories WHERE slug = ? OR id = ?", categoryStr, categoryStr).Scan(&catSlug)
		if err == nil && catSlug != "" {
			categoryStr = catSlug
		}
	}
	category := models.VideoCategory(categoryStr)

	description := strings.TrimSpace(r.FormValue("description"))

	// Retrieve uploaded video file
	file, _, err := r.FormFile("video")
	if err != nil {
		http.Error(w, `{"error":"video file is required in 'video' field"}`, http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Ensure destination directory exists
	if err := os.MkdirAll("data/masters", 0755); err != nil {
		http.Error(w, `{"error":"failed to initialize master storage"}`, http.StatusInternalServerError)
		return
	}
	_ = os.MkdirAll("data/thumbnails", 0755)

	videoID := randomID("vid")
	masterFilename := videoID + ".mp4"
	masterLocalPath := filepath.Join("data", "masters", masterFilename)

	destFile, err := os.Create(masterLocalPath)
	if err != nil {
		http.Error(w, `{"error":"failed to save video master"}`, http.StatusInternalServerError)
		return
	}
	defer destFile.Close()

	if _, err := io.Copy(destFile, file); err != nil {
		destFile.Close()
		_ = os.Remove(masterLocalPath)
		jsonError(w, http.StatusInternalServerError, "failed to write video file")
		return
	}
	_ = destFile.Close()

	// Handle optional uploaded thumbnail (allow raster images only; reject SVG/HTML XSS vectors)
	thumbnailURL := ""
	thumbFile, thumbHeader, thumbErr := r.FormFile("thumbnail")
	if thumbErr == nil && thumbHeader != nil {
		defer thumbFile.Close()
		thumbExt := strings.ToLower(filepath.Ext(thumbHeader.Filename))
		if thumbExt == ".jpg" || thumbExt == ".jpeg" || thumbExt == ".png" || thumbExt == ".webp" {
			sniffBuf := make([]byte, 512)
			n, _ := thumbFile.Read(sniffBuf)
			detected := http.DetectContentType(sniffBuf[:n])
			if strings.HasPrefix(detected, "image/jpeg") || strings.HasPrefix(detected, "image/png") || strings.HasPrefix(detected, "image/webp") {
				thumbFilename := videoID + thumbExt
				thumbLocalPath := filepath.Join("data", "thumbnails", thumbFilename)
				if tDest, err := os.Create(thumbLocalPath); err == nil {
					_, _ = tDest.Write(sniffBuf[:n])
					_, _ = io.Copy(tDest, io.LimitReader(thumbFile, 5<<20))
					tDest.Close()
					thumbnailURL = "/thumbnails/" + thumbFilename
				}
			}
		}
	}

	if thumbnailURL == "" {
		rawThumb := strings.TrimSpace(r.FormValue("thumbnail_url"))
		if strings.HasPrefix(rawThumb, "https://") || strings.HasPrefix(rawThumb, "http://") || strings.HasPrefix(rawThumb, "/thumbnails/") {
			thumbnailURL = rawThumb
		}
	}
	// If creator did not supply a custom thumbnail, extract the video's frame via FFmpeg.
	if thumbnailURL == "" {
		autoThumbFilename := videoID + ".jpg"
		autoThumbPath := filepath.Join("data", "thumbnails", autoThumbFilename)
		if err := extractThumbnailFunc(r.Context(), masterLocalPath, autoThumbPath); err == nil {
			thumbnailURL = "/thumbnails/" + autoThumbFilename
		}
	}

	// Probe real video duration and dimensions on the server (single source of truth).
	// Manual duration_bucket / duration_minutes form fields are intentionally ignored so
	// creators cannot misclassify short clips into higher milestone quota buckets.
	durationMinutes := 0.0
	meta, pErr := probeVideoFunc(r.Context(), masterLocalPath)
	if pErr == nil && meta.Duration > 0 {
		durationMinutes = meta.Duration / 60.0
	} else if errors.Is(pErr, exec.ErrNotFound) {
		log.Printf("[UploadVideo] ffprobe unavailable (%v); falling back to 2.0 min for %s", pErr, videoID)
		durationMinutes = 2.0
	} else {
		cleanupVideoMedia(videoID, thumbnailURL)
		jsonError(w, http.StatusBadRequest, "could not read video duration metadata; please upload a valid MP4, WebM, or MOV video")
		return
	}

	hlsURL := fmt.Sprintf("/api/playback/%s/master.m3u8", videoID)
	videoURL := fmt.Sprintf("/api/playback/%s/master.mp4", videoID)

	videoType := strings.ToLower(strings.TrimSpace(r.FormValue("video_type")))
	if videoType != "short" && videoType != "landscape" {
		if pErr == nil && meta.Width > 0 && meta.Height > 0 {
			if meta.Height > meta.Width {
				videoType = "short"
			} else {
				videoType = "landscape"
			}
		} else if durationMinutes <= 2.0 {
			videoType = "short"
		} else {
			videoType = "landscape"
		}
	}

	v := models.Video{
		ID:              videoID,
		UserID:          claims.UserID,
		CreatorName:     creatorName,
		CreatorTier:     creatorTier,
		Title:           title,
		Description:     description,
		Category:        category,
		VideoType:       videoType,
		DurationMinutes: durationMinutes,
		VideoURL:        videoURL,
		HLSURL:          hlsURL,
		HLSPath:         filepath.Join("data", "hls", videoID),
		MasterPath:      masterLocalPath,
		ThumbnailURL:    thumbnailURL,
		Status:          models.StatusPending,
		TranscodeStatus: "processing",
		ViewsCount:      0,
		LikesCount:      0,
		SharesCount:     0,
		CommentsCount:   0,
		TotalWatchMins:  0,
		TotalEarned:     0,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}

	query := `
		INSERT INTO videos (
			id, user_id, creator_name, creator_tier, title, description, category, video_type,
			duration_minutes, video_url, hls_url, hls_path, master_path, thumbnail_url,
			status, transcode_status, views_count, likes_count, shares_count,
			comments_count, total_watch_mins, total_earned, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err = database.DB.ExecContext(r.Context(), query,
		v.ID, v.UserID, v.CreatorName, v.CreatorTier, v.Title, v.Description, v.Category, v.VideoType,
		v.DurationMinutes, v.VideoURL, v.HLSURL, v.HLSPath, v.MasterPath, v.ThumbnailURL,
		v.Status, v.TranscodeStatus, v.ViewsCount, v.LikesCount, v.SharesCount,
		v.CommentsCount, v.TotalWatchMins, v.TotalEarned, v.CreatedAt, v.UpdatedAt,
	)
	if err != nil {
		cleanupVideoMedia(videoID, thumbnailURL)
		jsonError(w, http.StatusInternalServerError, "failed to create video record")
		return
	}

	// Launch background transcoding job (asynchronous ABR ladder generation)
	if transcode.DefaultTranscoder != nil {
		transcode.DefaultTranscoder.StartTranscodeJob(videoID)
	}

	// Trigger Push Notification to platform admins for review
	if PushSvc != nil {
		PushSvc.NotifyAdmins(push.Payload{
			Title:    "🎬 New Video Pending Review",
			Body:     fmt.Sprintf("%s uploaded '%s' for review.", v.CreatorName, v.Title),
			ImageURL: v.ThumbnailURL,
			Data: map[string]string{
				"screen": "admin_review",
				"id":     v.ID,
			},
		}, "review:"+v.ID)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Video uploaded successfully. Transcoding started in background.",
		"video":   v,
	})
}
