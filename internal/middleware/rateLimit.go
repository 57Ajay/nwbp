package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/config"
	"github.com/57ajay/nwbp/internal/utils"
)

// RateLimiter implements rate limiting using Redis
type RateLimiter struct {
	redis  *redis.Client
	config *config.Config
	logger *zap.Logger
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter(redis *redis.Client, config *config.Config, logger *zap.Logger) *RateLimiter {
	return &RateLimiter{
		redis:  redis,
		config: config,
		logger: logger,
	}
}

// Limit implements per-IP rate limiting
func (rl *RateLimiter) Limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Get client IP
		clientIP := rl.getClientIP(r)
		key := fmt.Sprintf("rate_limit:%s", clientIP)

		// Check rate limit
		allowed, remaining, resetAt := rl.checkRateLimit(r.Context(), key)

		// Set rate limit headers
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.config.API.RateLimit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))

		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(resetAt).Seconds())))
			utils.RespondError(w, http.StatusTooManyRequests, "Rate limit exceeded")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// LimitByUser implements per-user rate limiting (requires auth)
func (rl *RateLimiter) LimitByUser(limit int, duration time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Get user ID from context
			userID, ok := GetUserID(r.Context())
			if !ok {
				utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
				return
			}

			key := fmt.Sprintf("rate_limit:user:%s:%s", userID, r.URL.Path)

			// Check custom rate limit
			allowed, remaining, resetAt := rl.checkCustomRateLimit(r.Context(), key, limit, duration)

			// Set rate limit headers
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))

			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(resetAt).Seconds())))
				utils.RespondError(w, http.StatusTooManyRequests, "Rate limit exceeded for this operation")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// LimitByEndpoint implements per-endpoint rate limiting
func (rl *RateLimiter) LimitByEndpoint(endpoint string, limit int, duration time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clientIP := rl.getClientIP(r)
			key := fmt.Sprintf("rate_limit:endpoint:%s:%s", endpoint, clientIP)

			// Check endpoint-specific rate limit
			allowed, remaining, resetAt := rl.checkCustomRateLimit(r.Context(), key, limit, duration)

			// Set rate limit headers
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))

			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(resetAt).Seconds())))
				utils.RespondError(w, http.StatusTooManyRequests, "Rate limit exceeded for this endpoint")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// checkRateLimit checks if the request is within rate limits
func (rl *RateLimiter) checkRateLimit(ctx context.Context, key string) (bool, int, time.Time) {
	limit := rl.config.API.RateLimit
	duration := rl.config.API.RateLimitDuration

	return rl.checkCustomRateLimit(ctx, key, limit, duration)
}

// checkCustomRateLimit checks against a custom rate limit
func (rl *RateLimiter) checkCustomRateLimit(ctx context.Context, key string, limit int, duration time.Duration) (bool, int, time.Time) {
	now := time.Now()
	resetAt := now.Add(duration)

	// Use Redis pipeline for atomic operations
	pipe := rl.redis.Pipeline()

	// Increment counter
	incr := pipe.Incr(ctx, key)

	// Set expiry only if key is new
	pipe.Expire(ctx, key, duration)

	// Execute pipeline
	_, err := pipe.Exec(ctx)
	if err != nil {
		rl.logger.Error("Failed to check rate limit", zap.Error(err))
		// Allow request on error
		return true, limit, resetAt
	}

	// Get current count
	count := incr.Val()

	// Calculate remaining
	remaining := max(limit-int(count), 0)

	// Check if within limit
	allowed := count <= int64(limit)

	// Get actual TTL for accurate reset time
	ttl, err := rl.redis.TTL(ctx, key).Result()
	if err == nil && ttl > 0 {
		resetAt = now.Add(ttl)
	}

	return allowed, remaining, resetAt
}

// getClientIP extracts the client IP address from the request
func (rl *RateLimiter) getClientIP(r *http.Request) string {
	// Check X-Forwarded-For header
	xff := r.Header.Get("X-Forwarded-For")
	if xff != "" {
		// Take the first IP if there are multiple
		if idx := strings.Index(xff, ","); idx != -1 {
			xff = xff[:idx]
		}
		return strings.TrimSpace(xff)
	}

	// Check X-Real-IP header
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}

	// Fall back to RemoteAddr
	if idx := strings.LastIndex(r.RemoteAddr, ":"); idx != -1 {
		return r.RemoteAddr[:idx]
	}

	return r.RemoteAddr
}

// RateLimitConfig for custom rate limits
type RateLimitConfig struct {
	Requests int
	Duration time.Duration
}

// Common rate limit configurations
var (
	// Strict limit for sensitive operations
	StrictRateLimit = RateLimitConfig{
		Requests: 5,
		Duration: 1 * time.Minute,
	}

	// Medium limit for authenticated operations
	MediumRateLimit = RateLimitConfig{
		Requests: 30,
		Duration: 1 * time.Minute,
	}

	// Relaxed limit for read operations
	RelaxedRateLimit = RateLimitConfig{
		Requests: 100,
		Duration: 1 * time.Minute,
	}
)
