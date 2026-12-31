package main

import (
	"bufio"
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"creator-monetization-backend/database"
	"creator-monetization-backend/handlers"
	"creator-monetization-backend/logger"
	"creator-monetization-backend/middleware"
	kycCrypto "creator-monetization-backend/services/crypto"
	"creator-monetization-backend/services/playback"
	"creator-monetization-backend/services/push"
	"creator-monetization-backend/services/transcode"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
)

// loadDotEnv loads key=value pairs from .env without overriding already-set environment variables.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '='); idx > 0 {
			key := strings.TrimSpace(line[:idx])
			val := strings.TrimSpace(line[idx+1:])
			val = strings.Trim(val, `"'`)
			if key != "" && os.Getenv(key) == "" {
				_ = os.Setenv(key, val)
			}
		}
	}
}

// noDirListing wraps http.FileServer to prevent directory listing on static upload folders.
func noDirListing(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func main() {
	// 0. Load local .env if present (never overrides container/shell env vars)
	loadDotEnv(".env")

	// 1. Initialize Logger & validate security secrets
	logger.InitLogger()
	log.Println("[CreatorPlatform] Starting application...")
	if err := middleware.ValidateJWTSecret(); err != nil {
		log.Fatalf("[CreatorPlatform] Fatal config error: %v", err)
	}
	if err := kycCrypto.ValidateKeyAtStartup(); err != nil {
		log.Fatalf("[CreatorPlatform] Fatal KYC encryption config error: %v", err)
	}

	// 2. Initialize Database (MySQL with SQLite automatic fallback)
	db, err := database.InitDatabase()
	if err != nil {
		log.Fatalf("[CreatorPlatform] Fatal database initialization failure: %v", err)
	}
	defer db.Close()

	// 2.1 Initialize Video Transcoder & Storage
	if err := transcode.InitTranscoder(); err != nil {
		log.Printf("[CreatorPlatform] Warning: Transcoder initialization: %v", err)
	}

	// 2.2 Initialize Push Notification Service (Failure-Isolated)
	pushRepo := push.NewRepository(db)
	pushEnabled := os.Getenv("PUSH_ENABLED") == "true"
	credsFile := os.Getenv("FIREBASE_CREDENTIALS_FILE")
	if credsFile == "" {
		credsFile = "secrets/serviceAccountKey.json"
	}
	pushSvc := push.New(context.Background(), db, pushRepo, pushEnabled, credsFile)
	handlers.PushSvc = pushSvc
	pushHandler := push.NewHandler(pushSvc, pushRepo)

	// 3. Router & Global Middleware Stack
	r := chi.NewRouter()
	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.Recoverer)
	r.Use(middleware.RequestLogger)
	r.Use(middleware.SecurityHeaders)

	rl := middleware.NewRateLimiter()

	// Cross-Origin Resource Sharing (CORS) — strict allowlist
	allowedOrigins := map[string]bool{
		"https://entertainment.aurapictures.online": true,
		"http://localhost:5173":                     true,
		"http://localhost:2085":                     true,
		"http://127.0.0.1:5173":                     true,
		"http://127.0.0.1:2085":                     true,
	}
	if extra := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); extra != "" {
		for _, o := range strings.Split(extra, ",") {
			o = strings.TrimRight(strings.TrimSpace(o), "/")
			if o != "" {
				allowedOrigins[o] = true
			}
		}
	}
	playback.SetAllowedOrigins(allowedOrigins)

	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			origin := strings.TrimRight(strings.TrimSpace(req.Header.Get("Origin")), "/")
			if origin != "" && allowedOrigins[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD, PATCH")

			reqHeaders := req.Header.Get("Access-Control-Request-Headers")
			if reqHeaders != "" {
				w.Header().Set("Access-Control-Allow-Headers", reqHeaders)
			} else {
				w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, Content-Length, Accept-Encoding, Authorization, X-CSRF-Token, Range, Origin, Cache-Control, Pragma, X-Requested-With")
			}
			w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Content-Type, Authorization")
			w.Header().Set("Access-Control-Max-Age", "86400")

			if req.Method == http.MethodOptions {
				if origin != "" && !allowedOrigins[origin] {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			next.ServeHTTP(w, req)
		})
	})

	// Static Assets (Thumbnails & Channel Logos only; directory listing disabled)
	r.Handle("/thumbnails/*", http.StripPrefix("/thumbnails", noDirListing(http.FileServer(http.Dir("data/thumbnails")))))
	r.Handle("/logos/*", http.StripPrefix("/logos", noDirListing(http.FileServer(http.Dir("data/logos")))))

	// Root-level Playback Routes (for direct /playback proxy support; approved-only for guests)
	r.With(middleware.OptionalAuth).Get("/playback/{id}/master.m3u8", playback.ServeMasterPlaylist)
	r.With(middleware.OptionalAuth).Head("/playback/{id}/master.m3u8", playback.ServeMasterPlaylist)
	r.With(middleware.OptionalAuth).Get("/playback/{id}/{file}", playback.ServeSegmentFile)
	r.With(middleware.OptionalAuth).Head("/playback/{id}/{file}", playback.ServeSegmentFile)

	// 4. API Routes
	r.Route("/api", func(r chi.Router) {
		// Public Health Endpoint (with live DB ping)
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := db.PingContext(ctx); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"status":"unhealthy","database":"` + database.DriverName + `","version":"2.0.0"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"healthy","database":"` + database.DriverName + `","version":"2.0.0"}`))
		})

		// Push Notifications Subsystem (FCM)
		pushHandler.RegisterRoutes(r)

		// Public Auth (rate limited; Google Sign-In intentionally removed)
		r.With(rl.Limit("login", 10, time.Minute)).Post("/auth/login", handlers.Login)
		r.With(rl.Limit("register", 10, time.Hour)).Post("/auth/register", handlers.Register)
		r.With(rl.Limit("otp_send", 5, 10*time.Minute)).Post("/auth/send-otp", handlers.SendEmailOTP)
		r.With(rl.Limit("otp_verify", 10, 10*time.Minute)).Post("/auth/verify-otp", handlers.VerifyEmailOTP)
		r.With(rl.Limit("forgot", 5, time.Hour)).Post("/auth/forgot-password", handlers.ForgotPassword)
		r.With(rl.Limit("reset", 10, time.Hour)).Post("/auth/reset-password", handlers.ResetPassword)
		r.With(rl.Limit("del_pub", 5, time.Hour)).Post("/public/delete-account", handlers.PublicDeleteAccount)

		// User Profile, Account Deletion & Creator Branding (Protected)
		r.With(middleware.RequireAuth).Get("/user/profile", handlers.GetProfile)
		r.With(middleware.RequireAuth).Put("/user/profile", handlers.UpdateProfile)
		r.With(middleware.RequireAuth).Post("/user/channel-logo", handlers.UploadChannelLogo)
		r.With(middleware.RequireAuth).Delete("/user/account", handlers.DeleteOwnAccount)
		r.With(middleware.RequireAuth).Post("/user/delete-account", handlers.DeleteOwnAccount)
		r.With(middleware.RequireAuth).Get("/user/blocked", handlers.ListBlockedUsers)
		r.With(middleware.RequireAuth).Post("/users/{id}/block", handlers.BlockUser)
		r.With(middleware.RequireAuth).Delete("/users/{id}/block", handlers.UnblockUser)
		r.With(middleware.RequireAuth).Post("/reports", handlers.SubmitContentReport)

		// Public Videos & Feed
		r.With(middleware.OptionalAuth).Get("/videos", handlers.ListVideos)
		r.With(middleware.OptionalAuth).Get("/videos/{id}/playback", playback.GetPlaybackTicket)
		r.With(middleware.RequireAuth).Post("/videos", handlers.CreateVideo)
		r.With(middleware.RequireAuth, rl.Limit("upload", 15, time.Hour)).Post("/videos/upload", handlers.UploadVideo)
		r.With(middleware.RequireAuth, rl.Limit("engage", 60, time.Minute)).Post("/videos/{id}/like", handlers.LikeVideo)
		r.With(rl.Limit("engage", 60, time.Minute)).Post("/videos/{id}/share", handlers.ShareVideo)
		r.With(rl.Limit("engage", 60, time.Minute)).Post("/videos/{id}/view", handlers.ViewVideo)
		r.Get("/videos/{id}/comments", handlers.ListComments)
		r.With(middleware.RequireAuth, rl.Limit("comment", 20, time.Minute)).Post("/videos/{id}/comments", handlers.CreateComment)
		r.With(middleware.RequireAuth, rl.Limit("engage", 60, time.Minute)).Post("/creators/{id}/subscribe", handlers.ToggleSubscribe)
		r.With(middleware.RequireAuth).Get("/subscriptions", handlers.ListSubscriptions)

		// Adaptive Bitrate HLS Playback Engine (approved-only for guests; owner/admin for pending)
		r.With(middleware.OptionalAuth).Get("/playback/{id}/master.m3u8", playback.ServeMasterPlaylist)
		r.With(middleware.OptionalAuth).Head("/playback/{id}/master.m3u8", playback.ServeMasterPlaylist)
		r.With(middleware.OptionalAuth).Get("/playback/{id}/{file}", playback.ServeSegmentFile)
		r.With(middleware.OptionalAuth).Head("/playback/{id}/{file}", playback.ServeSegmentFile)

		// Wallet & Manual Payouts (Protected; payout gated by first milestone)
		r.With(middleware.RequireAuth).Get("/wallet/{id}", handlers.GetWallet)
		r.With(middleware.RequireAuth, rl.Limit("withdraw", 10, time.Hour)).Post("/wallet/withdraw", handlers.RequestWithdrawal)

		// Creator Monetization Eligibility & Quotas (Protected)
		r.With(middleware.RequireAuth).Get("/creator/eligibility", handlers.GetCreatorEligibility)
		r.With(middleware.RequireAuth).Get("/creator/{id}/eligibility", handlers.GetCreatorEligibility)

		// KYC Verification (Protected)
		r.With(middleware.RequireAuth).Post("/kyc", handlers.SubmitKYC)
		r.With(middleware.RequireAuth).Get("/kyc", handlers.GetKYC)

		// Platform Settings
		r.Get("/settings", handlers.GetPlatformSettings)

		// Video Categories (Public)
		r.Get("/categories", handlers.ListCategories)

		// Creator Support Chat (Protected)
		r.With(middleware.RequireAuth).Get("/support/thread", handlers.GetUserSupportThread)
		r.With(middleware.RequireAuth).Post("/support/message", handlers.SendUserSupportMessage)

		// Admin Moderation Desk (Protected by JWT and Admin Role)
		r.Route("/admin", func(r chi.Router) {
			r.Use(middleware.RequireAuth)
			r.Use(middleware.RequireAdmin)
			r.Get("/videos", handlers.AdminListVideos)
			r.Put("/videos/{id}/verify", handlers.AdminVerifyVideo)
			r.Delete("/videos/{id}", handlers.AdminDeleteVideo)
			r.Get("/users", handlers.AdminListUsers)
			r.Put("/users/{id}/toggle-active", handlers.AdminToggleUserActive)
			r.Put("/users/{id}/role", handlers.AdminUpdateUserRole)
			r.Delete("/users/{id}", handlers.AdminDeleteUser)
			r.Post("/users/{id}/block", handlers.AdminBlockUser)
			r.Post("/users/{id}/unblock", handlers.AdminUnblockUser)
			r.Post("/users/{id}/approve", handlers.AdminApproveUser)
			r.Post("/users/{id}/reject", handlers.AdminRejectUser)
			r.Get("/support/threads", handlers.AdminListSupportThreads)
			r.Get("/support/threads/{id}/messages", handlers.AdminGetSupportThreadMessages)
			r.Post("/support/threads/{id}/reply", handlers.AdminReplySupportThread)
			r.Put("/support/threads/{id}/status", handlers.AdminUpdateSupportStatus)
			r.Get("/categories", handlers.ListCategories)
			r.Post("/categories", handlers.AdminCreateCategory)
			r.Put("/categories/{id}", handlers.AdminUpdateCategory)
			r.Delete("/categories/{id}", handlers.AdminDeleteCategory)
			r.Get("/kyc", handlers.AdminListKYC)
			r.Get("/kyc/{id}/reveal", handlers.AdminRevealKYC)
			r.Put("/kyc/{id}/verify", handlers.AdminVerifyKYC)
			r.Get("/payouts", handlers.AdminListPayouts)
			r.Put("/payouts/{id}/settle", handlers.AdminSettlePayout)
			r.Get("/settings", handlers.GetPlatformSettings)
			r.Put("/settings", handlers.UpdatePlatformSettings)
			r.Get("/reports", handlers.AdminListReports)
			r.Put("/reports/{id}", handlers.AdminResolveReport)
		})
	})

	// 5. HTTP Server Configuration
	port := os.Getenv("PORT")
	if port == "" {
		port = "2085"
	}

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		ReadTimeout:       30 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("[CreatorPlatform] ✓ HTTP Server running on http://localhost:%s (Engine: %s)", port, database.DriverName)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server startup failed: %v", err)
		}
	}()

	// 6. Graceful Shutdown Listener
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("[CreatorPlatform] Initiating graceful shutdown...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	log.Println("[CreatorPlatform] Server exited cleanly.")
}
