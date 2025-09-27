package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/config"
	"github.com/57ajay/nwbp/internal/models"
	"github.com/57ajay/nwbp/internal/repository"
)

var (
	ErrInvalidCredentials = errors.New("invalid email/username or password")
	ErrUserNotFound       = errors.New("user not found")
	ErrUserNotActive      = errors.New("user account is not active")
	ErrEmailExists        = errors.New("email already exists")
	ErrUsernameExists     = errors.New("username already exists")
	ErrInvalidToken       = errors.New("invalid or expired token")
)

type AuthService struct {
	userRepo *repository.UserRepository
	config   *config.Config
	logger   *zap.Logger
	redis    *redis.Client
}

func NewAuthService(db *sqlx.DB, redis *redis.Client, config *config.Config, logger *zap.Logger) *AuthService {
	return &AuthService{
		userRepo: repository.NewUserRepository(db, redis, logger),
		config:   config,
		logger:   logger,
		redis:    redis,
	}
}

// JWTClaims represents the JWT claims
type JWTClaims struct {
	UserID   uuid.UUID `json:"user_id"`
	Email    string    `json:"email"`
	Username string    `json:"username"`
	Role     string    `json:"role"`
	jwt.RegisteredClaims
}

// TokenPair represents access and refresh tokens
type TokenPair struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// Register creates a new user account
func (s *AuthService) Register(ctx context.Context, req *models.UserRegistration) (*models.User, error) {
	// Check if email exists
	if exists, err := s.userRepo.EmailExists(ctx, req.Email); err != nil {
		return nil, fmt.Errorf("failed to check email: %w", err)
	} else if exists {
		return nil, ErrEmailExists
	}

	// Check if username exists
	if exists, err := s.userRepo.UsernameExists(ctx, req.Username); err != nil {
		return nil, fmt.Errorf("failed to check username: %w", err)
	} else if exists {
		return nil, ErrUsernameExists
	}

	// Hash password
	hashedPassword, err := models.HashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	// Create user
	user := &models.User{
		Email:        req.Email,
		Username:     req.Username,
		PasswordHash: hashedPassword,
		Role:         models.RoleReader, // Default role
		IsActive:     true,
		IsVerified:   false, // Require email verification
	}

	if req.FullName != "" {
		user.FullName = sql.NullString{String: req.FullName, Valid: true}
	}

	// Generate verification token
	verificationToken := uuid.New().String()
	user.VerificationToken = sql.NullString{String: verificationToken, Valid: true}

	// Save user to database
	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	// TODO: Send verification email asynchronously
	go s.sendVerificationEmail(user.Email, verificationToken)

	s.logger.Info("User registered successfully",
		zap.String("user_id", user.ID.String()),
		zap.String("email", user.Email))

	return user, nil
}

// Login authenticates a user and returns JWT tokens
func (s *AuthService) Login(ctx context.Context, req *models.UserLogin) (*TokenPair, *models.User, error) {
	// Find user by email or username
	user, err := s.userRepo.GetByEmailOrUsername(ctx, req.EmailOrUsername)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrInvalidCredentials
		}
		return nil, nil, fmt.Errorf("failed to find user: %w", err)
	}

	// Check if user is active
	if !user.IsActive {
		return nil, nil, ErrUserNotActive
	}

	// Verify password
	if !models.CheckPasswordHash(req.Password, user.PasswordHash) {
		// Log failed attempt
		s.logFailedLoginAttempt(ctx, user.ID, req.EmailOrUsername)
		return nil, nil, ErrInvalidCredentials
	}

	// Generate tokens
	tokens, err := s.generateTokenPair(user)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to generate tokens: %w", err)
	}

	// Update last login time
	if err := s.userRepo.UpdateLastLogin(ctx, user.ID); err != nil {
		s.logger.Error("Failed to update last login", zap.Error(err))
		// Don't fail the login for this
	}

	// Store refresh token in Redis
	refreshKey := fmt.Sprintf("refresh:%s:%s", user.ID, tokens.RefreshToken)
	if err := s.redis.Set(ctx, refreshKey, "1", 7*24*time.Hour).Err(); err != nil {
		s.logger.Error("Failed to store refresh token", zap.Error(err))
	}

	s.logger.Info("User logged in successfully",
		zap.String("user_id", user.ID.String()),
		zap.String("username", user.Username))

	return tokens, user, nil
}

// RefreshToken generates new tokens using a refresh token
func (s *AuthService) RefreshToken(ctx context.Context, refreshToken string) (*TokenPair, error) {
	// Parse and validate refresh token
	claims, err := s.validateToken(refreshToken)
	if err != nil {
		return nil, ErrInvalidToken
	}

	// Check if refresh token exists in Redis
	refreshKey := fmt.Sprintf("refresh:%s:%s", claims.UserID, refreshToken)
	exists, err := s.redis.Exists(ctx, refreshKey).Result()
	if err != nil || exists == 0 {
		return nil, ErrInvalidToken
	}

	// Get user to ensure they still exist and are active
	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil || !user.IsActive {
		return nil, ErrInvalidToken
	}

	// Delete old refresh token
	s.redis.Del(ctx, refreshKey)

	// Generate new token pair
	tokens, err := s.generateTokenPair(user)
	if err != nil {
		return nil, fmt.Errorf("failed to generate tokens: %w", err)
	}

	// Store new refresh token
	newRefreshKey := fmt.Sprintf("refresh:%s:%s", user.ID, tokens.RefreshToken)
	if err := s.redis.Set(ctx, newRefreshKey, "1", 7*24*time.Hour).Err(); err != nil {
		s.logger.Error("Failed to store refresh token", zap.Error(err))
	}

	return tokens, nil
}

// Logout invalidates the user's tokens
func (s *AuthService) Logout(ctx context.Context, userID uuid.UUID, accessToken string) error {
	// Add access token to blacklist
	blacklistKey := fmt.Sprintf("blacklist:%s", accessToken)
	if err := s.redis.Set(ctx, blacklistKey, "1", s.config.JWT.Expiry).Err(); err != nil {
		return fmt.Errorf("failed to blacklist token: %w", err)
	}

	// Remove all refresh tokens for the user
	pattern := fmt.Sprintf("refresh:%s:*", userID)
	iter := s.redis.Scan(ctx, 0, pattern, 0).Iterator()
	var keys []string

	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}

	if err := iter.Err(); err != nil {
		return fmt.Errorf("failed to scan refresh tokens: %w", err)
	}

	if len(keys) > 0 {
		if err := s.redis.Del(ctx, keys...).Err(); err != nil {
			return fmt.Errorf("failed to delete refresh tokens: %w", err)
		}
	}

	return nil
}

// ValidateToken validates and parses a JWT token
func (s *AuthService) ValidateToken(ctx context.Context, tokenString string) (*JWTClaims, error) {
	// Check if token is blacklisted
	blacklistKey := fmt.Sprintf("blacklist:%s", tokenString)
	exists, err := s.redis.Exists(ctx, blacklistKey).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to check blacklist: %w", err)
	}
	if exists > 0 {
		return nil, ErrInvalidToken
	}

	return s.validateToken(tokenString)
}

// Private helper methods

func (s *AuthService) generateTokenPair(user *models.User) (*TokenPair, error) {
	now := time.Now()
	expiresAt := now.Add(s.config.JWT.Expiry)

	// Create access token claims
	accessClaims := JWTClaims{
		UserID:   user.ID,
		Email:    user.Email,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    "news-platform",
			Subject:   user.ID.String(),
		},
	}

	// Generate access token
	accessToken := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims)
	accessTokenString, err := accessToken.SignedString([]byte(s.config.JWT.Secret))
	if err != nil {
		return nil, fmt.Errorf("failed to sign access token: %w", err)
	}

	// Create refresh token claims (longer expiry)
	refreshClaims := JWTClaims{
		UserID: user.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(7 * 24 * time.Hour)), // 7 days
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    "news-platform",
			Subject:   user.ID.String(),
		},
	}

	// Generate refresh token
	refreshToken := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims)
	refreshTokenString, err := refreshToken.SignedString([]byte(s.config.JWT.Secret))
	if err != nil {
		return nil, fmt.Errorf("failed to sign refresh token: %w", err)
	}

	return &TokenPair{
		AccessToken:  accessTokenString,
		RefreshToken: refreshTokenString,
		ExpiresAt:    expiresAt,
	}, nil
}

func (s *AuthService) validateToken(tokenString string) (*JWTClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &JWTClaims{}, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(s.config.JWT.Secret), nil
	})

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*JWTClaims)
	if !ok || !token.Valid {
		return nil, ErrInvalidToken
	}

	return claims, nil
}

func (s *AuthService) logFailedLoginAttempt(ctx context.Context, userID uuid.UUID, identifier string) {
	key := fmt.Sprintf("failed_login:%s", identifier)
	s.redis.Incr(ctx, key)
	s.redis.Expire(ctx, key, 15*time.Minute)

	// Check if we should lock the account after too many attempts
	count, _ := s.redis.Get(ctx, key).Int()
	if count > 5 {
		s.logger.Warn("Too many failed login attempts",
			zap.String("identifier", identifier),
			zap.Int("attempts", count))
		// TODO: Implement account locking mechanism
	}
}

func (s *AuthService) sendVerificationEmail(email, token string) {
	// TODO: Implement email sending
	s.logger.Info("Verification email would be sent",
		zap.String("email", email),
		zap.String("token", token))
}

// ChangePassword changes the user's password
func (s *AuthService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	// Get user
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}

	// Verify current password
	if !models.CheckPasswordHash(currentPassword, user.PasswordHash) {
		return ErrInvalidCredentials
	}

	// Hash new password
	hashedPassword, err := models.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Update password
	if err := s.userRepo.UpdatePassword(ctx, userID, hashedPassword); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	// Invalidate all existing tokens for this user
	pattern := fmt.Sprintf("refresh:%s:*", userID)
	iter := s.redis.Scan(ctx, 0, pattern, 0).Iterator()
	var keys []string

	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}

	if len(keys) > 0 {
		s.redis.Del(ctx, keys...)
	}

	s.logger.Info("Password changed successfully", zap.String("user_id", userID.String()))
	return nil
}

// ForgotPassword initiates the password reset process
func (s *AuthService) ForgotPassword(ctx context.Context, email string) error {
	// Generate reset token
	resetToken := uuid.New().String()
	expiresAt := time.Now().Add(1 * time.Hour)

	// Set reset token in database
	if err := s.userRepo.SetResetToken(ctx, email, resetToken, expiresAt); err != nil {
		// Don't reveal if email exists
		return nil
	}

	// TODO: Send reset email
	go s.sendPasswordResetEmail(email, resetToken)

	return nil
}

// ResetPassword completes the password reset process
func (s *AuthService) ResetPassword(ctx context.Context, token, newPassword string) error {
	// Get user by reset token
	user, err := s.userRepo.GetByResetToken(ctx, token)
	if err != nil {
		return ErrInvalidToken
	}

	// Hash new password
	hashedPassword, err := models.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Update password
	if err := s.userRepo.UpdatePassword(ctx, user.ID, hashedPassword); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	// Clear reset token
	if err := s.userRepo.ClearResetToken(ctx, user.ID); err != nil {
		s.logger.Error("Failed to clear reset token", zap.Error(err))
	}

	s.logger.Info("Password reset successful", zap.String("user_id", user.ID.String()))
	return nil
}

// VerifyEmail verifies the user's email address
func (s *AuthService) VerifyEmail(ctx context.Context, token string) error {
	// Verify email
	user, err := s.userRepo.VerifyEmail(ctx, token)
	if err != nil {
		return ErrInvalidToken
	}

	s.logger.Info("Email verified successfully",
		zap.String("user_id", user.ID.String()),
		zap.String("email", user.Email))
	return nil
}

// sendPasswordResetEmail sends password reset email
func (s *AuthService) sendPasswordResetEmail(email, token string) {
	// TODO: Implement email sending
	s.logger.Info("Password reset email would be sent",
		zap.String("email", email),
		zap.String("token", token))
}
