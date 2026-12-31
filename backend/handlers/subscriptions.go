package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/middleware"
	"creator-monetization-backend/models"
	"creator-monetization-backend/services/playback"

	"github.com/go-chi/chi/v5"
)

type SubscribedCreator struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	ChannelName      string `json:"channel_name"`
	ChannelLogo      string `json:"channel_logo"`
	Tier             string `json:"tier"`
	SubscribersCount int    `json:"subscribers_count"`
	VideosCount      int    `json:"videos_count"`
}

// ToggleSubscribe handles POST /api/creators/{id}/subscribe (RequireAuth).
// Body may optionally include {"unsubscribe": true|false}; if omitted it toggles.
func ToggleSubscribe(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	creatorID := strings.TrimSpace(chi.URLParam(r, "id"))
	if creatorID == "" {
		jsonError(w, http.StatusBadRequest, "creator id is required")
		return
	}
	if creatorID == claims.UserID {
		jsonError(w, http.StatusBadRequest, "you cannot subscribe to your own channel")
		return
	}

	var exists int
	if err := database.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users WHERE id = ?", creatorID).Scan(&exists); err != nil || exists == 0 {
		jsonError(w, http.StatusNotFound, "creator not found")
		return
	}

	var req struct {
		Unsubscribe *bool `json:"unsubscribe"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var currentlySubscribed bool
	var subID string
	err := database.DB.QueryRowContext(r.Context(),
		"SELECT id FROM subscriptions WHERE subscriber_id = ? AND creator_id = ?",
		claims.UserID, creatorID,
	).Scan(&subID)
	if err == nil && subID != "" {
		currentlySubscribed = true
	} else if err != nil && err != sql.ErrNoRows {
		jsonError(w, http.StatusInternalServerError, "failed to check subscription status")
		return
	}

	targetSubscribed := !currentlySubscribed
	if req.Unsubscribe != nil {
		targetSubscribed = !*req.Unsubscribe
	}

	if targetSubscribed && !currentlySubscribed {
		_, err = database.DB.ExecContext(r.Context(),
			"INSERT INTO subscriptions (id, subscriber_id, creator_id, created_at) VALUES (?, ?, ?, ?)",
			randomID("sub"), claims.UserID, creatorID, time.Now(),
		)
		if err != nil && !strings.Contains(strings.ToLower(err.Error()), "unique") && !strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			jsonError(w, http.StatusInternalServerError, "failed to subscribe")
			return
		}
	} else if !targetSubscribed && currentlySubscribed {
		_, err = database.DB.ExecContext(r.Context(),
			"DELETE FROM subscriptions WHERE subscriber_id = ? AND creator_id = ?",
			claims.UserID, creatorID,
		)
		if err != nil {
			jsonError(w, http.StatusInternalServerError, "failed to unsubscribe")
			return
		}
	}

	var count int
	_ = database.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM subscriptions WHERE creator_id = ?", creatorID).Scan(&count)

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"status":            "success",
		"creator_id":        creatorID,
		"subscribed":        targetSubscribed,
		"subscribers_count": count,
	})
}

// ListSubscriptions handles GET /api/subscriptions (RequireAuth).
// Returns subscribed creator IDs, creator profiles, and their latest approved videos.
func ListSubscriptions(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetUserFromContext(r)
	if claims == nil || claims.UserID == "" {
		jsonError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	rows, err := database.DB.QueryContext(r.Context(), `
		SELECT u.id, u.name, COALESCE(u.channel_name, u.name), COALESCE(u.channel_logo, ''), COALESCE(u.tier, 'silver'),
		       (SELECT COUNT(*) FROM subscriptions s2 WHERE s2.creator_id = u.id) AS subscribers_count,
		       (SELECT COUNT(*) FROM videos v2 WHERE v2.user_id = u.id AND v2.status = 'approved') AS videos_count
		FROM subscriptions s
		JOIN users u ON u.id = s.creator_id
		WHERE s.subscriber_id = ?
		ORDER BY s.created_at DESC
	`, claims.UserID)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to load subscriptions")
		return
	}
	defer rows.Close()

	creatorIDs := []string{}
	creators := []SubscribedCreator{}
	for rows.Next() {
		var c SubscribedCreator
		if scanErr := rows.Scan(&c.ID, &c.Name, &c.ChannelName, &c.ChannelLogo, &c.Tier, &c.SubscribersCount, &c.VideosCount); scanErr == nil {
			creatorIDs = append(creatorIDs, c.ID)
			creators = append(creators, c)
		}
	}
	// Close outer cursor before issuing follow-up queries (prevents SQLite MaxOpenConns(1) deadlock).
	rows.Close()

	videos := []models.Video{}
	if len(creatorIDs) > 0 {
		likedSet := map[string]bool{}
		if lRows, lErr := database.DB.QueryContext(r.Context(), "SELECT video_id FROM video_likes WHERE user_id = ?", claims.UserID); lErr == nil {
			for lRows.Next() {
				var vid string
				if err := lRows.Scan(&vid); err == nil {
					likedSet[vid] = true
				}
			}
			lRows.Close()
		}

		vRows, vErr := database.DB.QueryContext(r.Context(), `
			SELECT v.id, v.user_id, v.creator_name,
			       COALESCE(NULLIF(u.channel_name, ''), NULLIF(u.name, ''), v.creator_name),
			       COALESCE(u.channel_logo, ''),
			       v.creator_tier, v.title, COALESCE(v.description, ''), v.category,
			       COALESCE(v.video_type, 'landscape'), v.duration_minutes, COALESCE(v.video_url, ''), COALESCE(v.hls_url, ''),
			       COALESCE(v.thumbnail_url, ''), v.status, COALESCE(v.transcode_status, 'ready'),
			       v.views_count, v.likes_count, v.shares_count, v.comments_count,
			       v.total_watch_mins, v.total_earned, v.created_at, v.updated_at
			FROM videos v
			JOIN subscriptions s ON s.creator_id = v.user_id
			LEFT JOIN users u ON u.id = v.user_id
			WHERE s.subscriber_id = ? AND v.status = 'approved'
			ORDER BY v.created_at DESC
		`, claims.UserID)
		if vErr == nil {
			defer vRows.Close()
			baseURL := playback.GetPublicAPIBaseURL(r)
			for vRows.Next() {
				var v models.Video
				if scanErr := vRows.Scan(
					&v.ID, &v.UserID, &v.CreatorName, &v.ChannelName, &v.ChannelLogo,
					&v.CreatorTier, &v.Title, &v.Description, &v.Category, &v.VideoType,
					&v.DurationMinutes, &v.VideoURL, &v.HLSURL, &v.ThumbnailURL, &v.Status, &v.TranscodeStatus,
					&v.ViewsCount, &v.LikesCount, &v.SharesCount, &v.CommentsCount, &v.TotalWatchMins,
					&v.TotalEarned, &v.CreatedAt, &v.UpdatedAt,
				); scanErr == nil {
					v.IsLiked = likedSet[v.ID]
					if v.TranscodeStatus == "ready" || v.HLSURL != "" {
						token, _ := playback.GeneratePlaybackToken(v.ID, 4*time.Hour)
						v.HLSURL = fmt.Sprintf("%s/api/playback/%s/master.m3u8?token=%s", baseURL, v.ID, token)
					}
					videos = append(videos, v)
				}
			}
		}
	}

	jsonResponse(w, http.StatusOK, map[string]interface{}{
		"creator_ids": creatorIDs,
		"creators":    creators,
		"videos":      videos,
	})
}

