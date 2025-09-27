package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/config"
	"github.com/57ajay/nwbp/internal/database"
	"github.com/57ajay/nwbp/internal/handlers"
	customMiddleware "github.com/57ajay/nwbp/internal/middleware"
	"github.com/57ajay/nwbp/internal/models"
	"github.com/57ajay/nwbp/internal/service"
	"github.com/57ajay/nwbp/internal/utils"
)

func main() {
	// Loading the configuration
	cfg, err := config.Load()
	if err != nil {
		fmt.Printf("Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// Initializing the loggers
	if err := utils.InitLogger(cfg.Server.Env); err != nil {
		fmt.Printf("Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer utils.Sync()

	logger := utils.GetLogger()
	logger.Info("Starting News Platform Server",
		zap.String("env", cfg.Server.Env),
		zap.String("port", cfg.Server.Port),
	)

	// Initializing database connections
	db, err := database.NewDatabase(
		cfg.Database.GetDSN(),
		cfg.Redis.GetRedisAddr(),
		cfg.Redis.Password,
		cfg.Redis.DB,
	)
	if err != nil {
		logger.Fatal("Failed to initialize database", zap.Error(err))
	}
	defer db.Close()

	// router setup
	router := setupRouter(cfg, db, logger)

	// HTTP server
	server := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("HTTP server starting", zap.String("port", cfg.Server.Port))
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("Failed to start server", zap.Error(err))
		}
	}()

	// TODO: Start gRPC server in another goroutine
	// go startGRPCServer(cfg, db, logger)

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down server...")

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		logger.Fatal("Server forced to shutdown", zap.Error(err))
	}

	logger.Info("Server shutdown complete")
}

func setupRouter(cfg *config.Config, db *database.DB, logger *zap.Logger) *chi.Mux {
	router := chi.NewRouter()

	// Initialize services
	authService := service.NewAuthService(db.SQL, db.Redis, cfg, logger)
	postService := service.NewPostService(db.SQL, db.Redis, cfg, logger)

	// Initialize custom middleware
	authMiddleware := customMiddleware.NewAuthMiddleware(authService, logger)
	rateLimiter := customMiddleware.NewRateLimiter(db.Redis, cfg, logger)

	// Global middleware
	router.Use(middleware.RequestID)
	router.Use(middleware.RealIP)
	router.Use(middleware.Logger)
	router.Use(middleware.Recoverer)
	router.Use(middleware.Timeout(60 * time.Second))

	// CORS configuration
	router.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://localhost:8080", "https://yourdomain.com"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "X-Session-ID"},
		ExposedHeaders:   []string{"Link", "X-RateLimit-Limit", "X-RateLimit-Remaining", "X-RateLimit-Reset"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Apply global rate limiting
	router.Use(rateLimiter.Limit)

	// Health check endpoint (no rate limit)
	router.Get("/health", healthCheckHandler(db))

	// API version endpoint
	router.Get("/api/v1", func(w http.ResponseWriter, r *http.Request) {
		utils.RespondJSON(w, http.StatusOK, map[string]string{
			"message": "News Platform API v1",
			"status":  "operational",
			"version": "1.0.0",
		})
	})

	// API routes
	router.Route("/api/v1", func(r chi.Router) {
		// Auth routes
		authHandler := handlers.NewAuthHandler(authService, logger)
		r.Route("/auth", func(r chi.Router) {
			// Apply stricter rate limiting for auth endpoints
			r.Use(rateLimiter.LimitByEndpoint("auth", 10, 1*time.Minute))

			// Public auth routes
			r.Post("/register", authHandler.Register)
			r.Post("/login", authHandler.Login)
			r.Post("/refresh", authHandler.RefreshToken)
			r.Post("/forgot-password", authHandler.ForgotPassword)
			r.Post("/reset-password", authHandler.ResetPassword)
			r.Get("/verify-email", authHandler.VerifyEmail)

			// Protected auth routes
			r.Group(func(r chi.Router) {
				r.Use(authMiddleware.RequireAuth)
				r.Post("/logout", authHandler.Logout)
				r.Post("/change-password", authHandler.ChangePassword)
			})
		})

		// Post routes
		postHandler := handlers.NewPostHandler(postService, logger)
		r.Route("/posts", func(r chi.Router) {
			// Public routes with optional auth
			r.Group(func(r chi.Router) {
				r.Use(authMiddleware.OptionalAuth)
				r.Get("/", postHandler.ListPosts)
				r.Get("/trending", postHandler.GetTrendingPosts)
				r.Get("/slug/{slug}", postHandler.GetPostBySlug)
				r.Get("/{id}", postHandler.GetPost)
			})

			// Protected routes - require authentication
			r.Group(func(r chi.Router) {
				r.Use(authMiddleware.RequireAuth)

				// Author-only routes
				r.Group(func(r chi.Router) {
					r.Use(authMiddleware.RequireRole(models.RoleAuthor, models.RoleEditor, models.RoleAdmin))
					r.Post("/", postHandler.CreatePost)
					r.Put("/{id}", postHandler.UpdatePost)
					r.Delete("/{id}", postHandler.DeletePost)
					r.Get("/{id}/stats", postHandler.GetPostStats)
				})

				// Any authenticated user routes
				r.Post("/{id}/like", rateLimiter.LimitByUser(30, 1*time.Minute)(
					http.HandlerFunc(postHandler.ToggleLike)).ServeHTTP)
				r.Post("/{id}/view", postHandler.RecordView)
			})
		})

		// TODO: Add more routes as needed
		// - Categories management
		// - Comments
		// - User profiles
		// - Admin panel
		// - Analytics
	})

	// Static files (if needed)
	// router.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))

	return router
}

func healthCheckHandler(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		health := map[string]any{
			"status":    "healthy",
			"timestamp": time.Now().UTC(),
			"checks":    map[string]string{},
		}

		// Check database connectivity
		if err := db.SQL.PingContext(ctx); err != nil {
			health["status"] = "unhealthy"
			health["checks"].(map[string]string)["database"] = "down"
			utils.RespondJSON(w, http.StatusServiceUnavailable, health)
			return
		}
		health["checks"].(map[string]string)["database"] = "up"

		// Check Redis connectivity
		if err := db.Redis.Ping(ctx).Err(); err != nil {
			health["status"] = "unhealthy"
			health["checks"].(map[string]string)["redis"] = "down"
			utils.RespondJSON(w, http.StatusServiceUnavailable, health)
			return
		}
		health["checks"].(map[string]string)["redis"] = "up"

		utils.RespondJSON(w, http.StatusOK, health)
	}
}

// TODO: Implement gRPC server
func startGRPCServer(cfg *config.Config, db *database.DB, logger *zap.Logger) {
	// Implementation for gRPC server
	logger.Info("gRPC server would start here", zap.String("port", cfg.Server.GRPCPort))
}
