package handlers

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/middleware"
	"github.com/57ajay/nwbp/internal/models"
	"github.com/57ajay/nwbp/internal/service"
	"github.com/57ajay/nwbp/internal/utils"
)

// PostHandler handles post-related endpoints
type PostHandler struct {
	postService *service.PostService
	logger      *zap.Logger
}

// NewPostHandler creates a new post handler
func NewPostHandler(postService *service.PostService, logger *zap.Logger) *PostHandler {
	return &PostHandler{
		postService: postService,
		logger:      logger,
	}
}

// Routes sets up post routes
func (h *PostHandler) Routes() chi.Router {
	r := chi.NewRouter()

	// Public endpoints (with optional auth for likes check)
	r.Group(func(r chi.Router) {
		r.Get("/", h.ListPosts)
		r.Get("/trending", h.GetTrendingPosts)
		r.Get("/slug/{slug}", h.GetPostBySlug)
		r.Get("/{id}", h.GetPost)
		r.Get("/{id}/stats", h.GetPostStats)
	})

	// Protected endpoints - require authentication
	r.Group(func(r chi.Router) {
		r.Post("/", h.CreatePost)
		r.Put("/{id}", h.UpdatePost)
		r.Delete("/{id}", h.DeletePost)
		r.Post("/{id}/like", h.ToggleLike)
		r.Post("/{id}/view", h.RecordView)
	})

	return r
}

// CreatePost creates a new post
func (h *PostHandler) CreatePost(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	var req models.PostCreate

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

	// Create post
	post, err := h.postService.CreatePost(r.Context(), userID, &req)
	if err != nil {
		switch err {
		case service.ErrUnauthorized:
			utils.RespondError(w, http.StatusForbidden, "You don't have permission to create posts")
		case service.ErrSlugExists:
			utils.RespondError(w, http.StatusConflict, "A post with this slug already exists")
		case service.ErrCategoryNotFound:
			utils.RespondError(w, http.StatusBadRequest, "Category not found")
		default:
			h.logger.Error("Failed to create post", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to create post")
		}
		return
	}

	utils.RespondJSON(w, http.StatusCreated, post.ToResponse(true))
}

// UpdatePost updates an existing post
func (h *PostHandler) UpdatePost(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	// Get post ID from URL
	postIDStr := chi.URLParam(r, "id")
	postID, err := uuid.Parse(postIDStr)
	if err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid post ID")
		return
	}

	var req models.PostUpdate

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

	// Update post
	post, err := h.postService.UpdatePost(r.Context(), userID, postID, &req)
	if err != nil {
		switch err {
		case service.ErrPostNotFound:
			utils.RespondError(w, http.StatusNotFound, "Post not found")
		case service.ErrUnauthorized:
			utils.RespondError(w, http.StatusForbidden, "You don't have permission to update this post")
		case service.ErrSlugExists:
			utils.RespondError(w, http.StatusConflict, "A post with this slug already exists")
		default:
			h.logger.Error("Failed to update post", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to update post")
		}
		return
	}

	utils.RespondJSON(w, http.StatusOK, post.ToResponse(true))
}

// GetPost retrieves a post by ID
func (h *PostHandler) GetPost(w http.ResponseWriter, r *http.Request) {
	// Get post ID from URL
	postIDStr := chi.URLParam(r, "id")
	postID, err := uuid.Parse(postIDStr)
	if err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid post ID")
		return
	}

	// Get optional user ID from context
	var userID *uuid.UUID
	if id, ok := middleware.GetUserID(r.Context()); ok {
		userID = &id
	}

	// Get post
	post, err := h.postService.GetPost(r.Context(), postID, userID)
	if err != nil {
		if err == service.ErrPostNotFound {
			utils.RespondError(w, http.StatusNotFound, "Post not found")
		} else {
			h.logger.Error("Failed to get post", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to get post")
		}
		return
	}

	utils.RespondJSON(w, http.StatusOK, post.ToResponse(true))
}

// GetPostBySlug retrieves a post by slug
func (h *PostHandler) GetPostBySlug(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	if slug == "" {
		utils.RespondError(w, http.StatusBadRequest, "Slug is required")
		return
	}

	// Get optional user ID from context
	var userID *uuid.UUID
	if id, ok := middleware.GetUserID(r.Context()); ok {
		userID = &id
	}

	// Get session ID for view tracking
	sessionID := r.Header.Get("X-Session-ID")
	if sessionID == "" {
		// Generate a session ID if not provided
		sessionID = uuid.New().String()
	}

	// Get post
	post, err := h.postService.GetPostBySlug(r.Context(), slug, userID, sessionID)
	if err != nil {
		if err == service.ErrPostNotFound {
			utils.RespondError(w, http.StatusNotFound, "Post not found")
		} else {
			h.logger.Error("Failed to get post by slug", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to get post")
		}
		return
	}

	utils.RespondJSON(w, http.StatusOK, post.ToResponse(true))
}

// ListPosts retrieves posts with filters
func (h *PostHandler) ListPosts(w http.ResponseWriter, r *http.Request) {
	// Parse query parameters
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}

	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if perPage < 1 || perPage > 100 {
		perPage = 10
	}

	// Build filters
	filters := &models.PostFilters{
		Query:   r.URL.Query().Get("q"),
		Status:  r.URL.Query().Get("status"),
		OrderBy: r.URL.Query().Get("order_by"),
		Order:   r.URL.Query().Get("order"),
	}

	// Parse author_id
	if authorID := r.URL.Query().Get("author_id"); authorID != "" {
		if id, err := uuid.Parse(authorID); err == nil {
			filters.AuthorID = &id
		}
	}

	// Parse category_id
	if categoryID := r.URL.Query().Get("category_id"); categoryID != "" {
		if id, err := uuid.Parse(categoryID); err == nil {
			filters.CategoryID = &id
		}
	}

	// Parse is_featured
	if featured := r.URL.Query().Get("is_featured"); featured != "" {
		if val, err := strconv.ParseBool(featured); err == nil {
			filters.IsFeatured = &val
		}
	}

	// Get optional user ID from context
	var userID *uuid.UUID
	if id, ok := middleware.GetUserID(r.Context()); ok {
		userID = &id
	}

	// Get posts
	posts, pagination, err := h.postService.ListPosts(r.Context(), filters, page, perPage, userID)
	if err != nil {
		h.logger.Error("Failed to list posts", zap.Error(err))
		utils.RespondError(w, http.StatusInternalServerError, "Failed to list posts")
		return
	}

	// Convert to responses
	responses := make([]models.PostResponse, len(posts))
	for i, post := range posts {
		responses[i] = post.ToResponse(false) // Don't include full content in list
	}

	utils.RespondPaginated(w, http.StatusOK, responses, pagination.Page, pagination.PerPage, pagination.Total)
}

// GetTrendingPosts retrieves trending posts
func (h *PostHandler) GetTrendingPosts(w http.ResponseWriter, r *http.Request) {
	// Parse limit
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 50 {
		limit = 10
	}

	// Get optional user ID from context
	var userID *uuid.UUID
	if id, ok := middleware.GetUserID(r.Context()); ok {
		userID = &id
	}

	// Get trending posts
	posts, err := h.postService.GetTrendingPosts(r.Context(), limit, userID)
	if err != nil {
		h.logger.Error("Failed to get trending posts", zap.Error(err))
		utils.RespondError(w, http.StatusInternalServerError, "Failed to get trending posts")
		return
	}

	// Convert to responses
	responses := make([]models.PostResponse, len(posts))
	for i, post := range posts {
		responses[i] = post.ToResponse(false) // Don't include full content
	}

	utils.RespondJSON(w, http.StatusOK, responses)
}

// DeletePost deletes a post
func (h *PostHandler) DeletePost(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	// Get post ID from URL
	postIDStr := chi.URLParam(r, "id")
	postID, err := uuid.Parse(postIDStr)
	if err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid post ID")
		return
	}

	// Delete post
	if err := h.postService.DeletePost(r.Context(), userID, postID); err != nil {
		switch err {
		case service.ErrPostNotFound:
			utils.RespondError(w, http.StatusNotFound, "Post not found")
		case service.ErrUnauthorized:
			utils.RespondError(w, http.StatusForbidden, "You don't have permission to delete this post")
		default:
			h.logger.Error("Failed to delete post", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to delete post")
		}
		return
	}

	response := map[string]string{
		"message": "Post deleted successfully",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// ToggleLike toggles like on a post
func (h *PostHandler) ToggleLike(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	// Get post ID from URL
	postIDStr := chi.URLParam(r, "id")
	postID, err := uuid.Parse(postIDStr)
	if err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid post ID")
		return
	}

	// Toggle like
	liked, err := h.postService.ToggleLike(r.Context(), postID, userID)
	if err != nil {
		if err == service.ErrPostNotFound {
			utils.RespondError(w, http.StatusNotFound, "Post not found")
		} else {
			h.logger.Error("Failed to toggle like", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to toggle like")
		}
		return
	}

	response := map[string]any{
		"liked": liked,
		"message": func() string {
			if liked {
				return "Post liked"
			}
			return "Post unliked"
		}(),
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// RecordView records a view for analytics
func (h *PostHandler) RecordView(w http.ResponseWriter, r *http.Request) {
	// Get post ID from URL
	postIDStr := chi.URLParam(r, "id")
	postID, err := uuid.Parse(postIDStr)
	if err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid post ID")
		return
	}

	// Get optional user ID from context
	var userID *uuid.UUID
	if id, ok := middleware.GetUserID(r.Context()); ok {
		userID = &id
	}

	// Get session ID
	sessionID := r.Header.Get("X-Session-ID")
	if sessionID == "" {
		sessionID = uuid.New().String()
	}

	// Record view (this is done asynchronously in GetPostBySlug, but let's provide explicit endpoint too)
	go func() {
		if err := h.postService.RecordView(r.Context(), postID, userID, sessionID); err != nil {
			h.logger.Error("Failed to record view", zap.Error(err))
		}
	}()

	response := map[string]string{
		"message": "View recorded",
	}

	utils.RespondJSON(w, http.StatusOK, response)
}

// GetPostStats retrieves post statistics (author/admin only)
func (h *PostHandler) GetPostStats(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context
	userID, ok := middleware.GetUserID(r.Context())
	if !ok {
		utils.RespondError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	// Get post ID from URL
	postIDStr := chi.URLParam(r, "id")
	postID, err := uuid.Parse(postIDStr)
	if err != nil {
		utils.RespondError(w, http.StatusBadRequest, "Invalid post ID")
		return
	}

	// Get stats
	stats, err := h.postService.GetPostStats(r.Context(), postID, userID)
	if err != nil {
		switch err {
		case service.ErrPostNotFound:
			utils.RespondError(w, http.StatusNotFound, "Post not found")
		case service.ErrUnauthorized:
			utils.RespondError(w, http.StatusForbidden, "You don't have permission to view post statistics")
		default:
			h.logger.Error("Failed to get post stats", zap.Error(err))
			utils.RespondError(w, http.StatusInternalServerError, "Failed to get post statistics")
		}
		return
	}

	utils.RespondJSON(w, http.StatusOK, stats)
}
