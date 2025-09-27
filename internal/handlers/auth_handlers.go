package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/middleware"
	"github.com/57ajay/nwbp/internal/models"
	"github.com/57ajay/nwbp/internal/service"
	"github.com/57ajay/nwbp/internal/utils"
)

// AuthHandler handles authentication endpoints
type AuthHandler struct {
	authService *service.AuthService
	logger      *zap.Logger
}

// NewAuthHandler creates a new auth handler
func NewAuthHandler(authService *service.AuthService, logger *zap.Logger) *AuthHandler {
	return &AuthHandler{
		authService: authService,
		logger:      logger,
	}
}

// Routes sets up auth routes
func (h *AuthHandler) Routes() chi.Router {
	r := chi.NewRouter()

	// Public endpoints
	r.Post("/register", h.Register)
	r.Post("/login", h.Login)
	r.Post("/refresh", h.RefreshToken)
	r.Post("/forgot-password", h.ForgotPassword)
	r.Post("/reset-password", h.ResetPassword)
	r.Get("/verify-email", h.VerifyEmail)

	// Protected endpoints
	r.Group(func(r chi.Router) {
		// These routes require authentication
		r.Post("/logout", h.Logout)
		r.Post("/change-password", h.ChangePassword)
	})

	return r
}

// Register handles user registration
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req models.UserRegistration

	// Parse and validate request
	if err := utils.ParseJSON(r, &req); err != nil {
		details := utils.ValidationErrors(err)
		if len(details) > 0 {
			utils.RespondErrorWithDetails(w, http.StatusBadRequest, "Validation failed", details)
		} else {
			utils.RespondError(w, http.StatusBadRequest, "Invalid request body")
		}
		return
	}

	// Register user
	user, err := h.authService.Register(r.Context(), &req)
	if err != nil {
		switch err {
		case service.ErrEmailExists:
			utils.RespondError(w, http.StatusConflict, "Email already exists")
		case service.ErrUsernameExists:
			utils.RespondError(w, http.StatusConflict, "Username already exists")
		default:
			h.logger.Error("Registration failed", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Registration failed")
		}
		return
	}

	// Return user response
	response := map[string]any{
		"user":    user.ToResponse(true),
		"message": "Registration successful.",
	}

	utils.RespondJSON(w, http.StatusCreated, response)
}

// Login handles user authentication
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req models.UserLogin

	// Parse and validate request
	if err := utils.ParseJSON(r, &req); err != nil {
		details := utils.ValidationErrors(err)
		if len(details) > 0 {
			utils.RespondErrorWithDetails(w, http.StatusBadRequest, "Validation failed", details)
		} else {
			utils.RespondError(w, http.StatusBadRequest, "Invalid request body")
		}
		return
	}

	// Authenticate user
	tokens, user, err := h.authService.Login(r.Context(), &req)
	if err != nil {
		switch err {
		case service.ErrInvalidCredentials:
			utils.RespondError(w, http.StatusUnauthorized, "Invalid email/username or password")
		case service.ErrUserNotActive:
			utils.RespondError(w, http.StatusForbidden, "Account is not active")
		default:
			h.logger.Error("Login failed", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Login failed")
		}
		return
	}

	// Return tokens and user info
	response := map[string]any{
		"tokens": tokens,
		"user":   user.ToResponse(true),
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// RefreshToken handles token refresh
func (h *AuthHandler) RefreshToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token" validate:"required"`
	}

	// Parse and validate request
	if err := utils.ParseJSON(r, &req); err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Refresh tokens
	tokens, err := h.authService.RefreshToken(r.Context(), req.RefreshToken)
	if err != nil {
		if err == service.ErrInvalidToken {
			utils.RespondError(w, http.StatusUnauthorized, "Invalid or expired refresh token")
		} else {
			h.logger.Error("Token refresh failed", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Token refresh failed")
		}
		return
	}

	utils.RespondJSON(w, http.StatusOK, tokens)
}

// Logout handles user logout
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	// Get user ID and token from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	token, _ := middleware.GetToken(r.Context())

	// Logout user
	if err := h.authService.Logout(r.Context(), userID, token); err != nil {
		h.logger.Error("Logout failed", zap.Error(err))
		utils.RespondError(w, http.StatusInternalServerError, "Logout failed")
		return
	}

	response := map[string]string{
		"message": "Logged out successfully",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// ChangePassword handles password change for authenticated users
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password" validate:"required"`
		NewPassword     string `json:"new_password" validate:"required,min=8,max=100"`
	}

	// Parse and validate request
	if err := utils.ParseJSON(r, &req); err != nil {
		details := utils.ValidationErrors(err)
		if len(details) > 0 {
			utils.RespondErrorWithDetails(w, http.StatusBadRequest, "Validation failed", details)
		} else {
			utils.RespondError(w, http.StatusBadRequest, "Invalid request body")
		}
		return
	}

	// Get user ID from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	// Change password
	if err := h.authService.ChangePassword(r.Context(), userID, req.CurrentPassword, req.NewPassword); err != nil {
		if err == service.ErrInvalidCredentials {
			utils.RespondError(w, http.StatusUnauthorized, "Current password is incorrect")
		} else {
			h.logger.Error("Password change failed", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Password change failed")
		}
		return
	}

	response := map[string]string{
		"message": "Password changed successfully",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// ForgotPassword initiates password reset
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email" validate:"required,email"`
	}

	// Parse and validate request
	if err := utils.ParseJSON(r, &req); err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid email address")
		return
	}

	// Initiate password reset
	if err := h.authService.ForgotPassword(r.Context(), req.Email); err != nil {
		// Don't reveal if email exists or not
		h.logger.Info("Password reset requested for non-existent email", zap.String("email", req.Email))
	}

	// Always return success to prevent email enumeration
	response := map[string]string{
		"message": "If your email is registered, you will receive password reset instructions",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// ResetPassword completes password reset
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token" validate:"required"`
		NewPassword string `json:"new_password" validate:"required,min=8,max=100"`
	}

	// Parse and validate request
	if err := utils.ParseJSON(r, &req); err != nil {
		details := utils.ValidationErrors(err)
		if len(details) > 0 {
			utils.RespondErrorWithDetails(w, http.StatusBadRequest, "Validation failed", details)
		} else {
			utils.RespondError(w, http.StatusBadRequest, "Invalid request body")
		}
		return
	}

	// Reset password
	if err := h.authService.ResetPassword(r.Context(), req.Token, req.NewPassword); err != nil {
		if err == service.ErrInvalidToken {
			utils.RespondError(w, http.StatusBadRequest, "Invalid or expired reset token")
		} else {
			h.logger.Error("Password reset failed", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Password reset failed")
		}
		return
	}

	response := map[string]string{
		"message": "Password reset successful. You can now login with your new password",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// VerifyEmail verifies user email
func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		utils.RespondError(w, http.StatusBadRequest, "Verification token is required")
		return
	}

	// Verify email
	if err := h.authService.VerifyEmail(r.Context(), token); err != nil {
		if err == service.ErrInvalidToken {
			utils.RespondError(w, http.StatusBadRequest, "Invalid or expired verification token")
		} else {
			h.logger.Error("Email verification failed", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Email verification failed")
		}
		return
	}

	response := map[string]string{
		"message": "Email verified successfully. You can now login to your account",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}
