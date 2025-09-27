package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/config"
	"github.com/57ajay/nwbp/internal/models"
	"github.com/57ajay/nwbp/internal/repository"
)

var (
	ErrPostNotFound      = errors.New("post not found")
	ErrUnauthorized      = errors.New("unauthorized to perform this action")
	ErrSlugExists        = errors.New("slug already exists")
	ErrCategoryNotFound  = errors.New("category not found")
	ErrCommentNotAllowed = errors.New("comments are not allowed on this post")
)

type PostService struct {
	postRepo *repository.PostRepository
	userRepo *repository.UserRepository
	config   *config.Config
	logger   *zap.Logger
	redis    *redis.Client
}

func NewPostService(db *sqlx.DB, redis *redis.Client, config *config.Config, logger *zap.Logger) *PostService {
	return &PostService{
		postRepo: repository.NewPostRepository(db, redis, logger),
		userRepo: repository.NewUserRepository(db, redis, logger),
		config:   config,
		logger:   logger,
		redis:    redis,
	}
}

// CreatePost creates a new post
func (s *PostService) CreatePost(ctx context.Context, userID uuid.UUID, req *models.PostCreate) (*models.Post, error) {
	// Verify user can write
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if !user.CanWrite() {
		return nil, ErrUnauthorized
	}

	// Generate slug if not provided
	slug := req.Slug
	if slug == "" {
		slug = models.GenerateSlug(req.Title)
	}

	// Create post object
	post := &models.Post{
		AuthorID:      userID,
		Title:         req.Title,
		Slug:          slug,
		Content:       req.Content,
		Status:        models.StatusDraft,
		ShowStats:     true,
		AllowComments: true,
	}

	// Set optional fields
	if req.Excerpt != "" {
		post.Excerpt = sql.NullString{String: req.Excerpt, Valid: true}
	}

	if req.FeaturedImageURL != "" {
		post.FeaturedImageURL = sql.NullString{String: req.FeaturedImageURL, Valid: true}
	}

	if req.CategoryID != nil {
		post.CategoryID = uuid.NullUUID{UUID: *req.CategoryID, Valid: true}
	}

	if req.Status != "" {
		post.Status = req.Status
	}

	if req.ShowStats != nil {
		post.ShowStats = *req.ShowStats
	}

	if req.AllowComments != nil {
		post.AllowComments = *req.AllowComments
	}

	if req.IsFeatured != nil {
		post.IsFeatured = *req.IsFeatured
	}

	if req.MetaTitle != "" {
		post.MetaTitle = sql.NullString{String: req.MetaTitle, Valid: true}
	}

	if req.MetaDescription != "" {
		post.MetaDescription = sql.NullString{String: req.MetaDescription, Valid: true}
	}

	if len(req.MetaKeywords) > 0 {
		post.MetaKeywords = req.MetaKeywords
	}

	// Set published_at if status is published
	if post.Status == models.StatusPublished {
		now := time.Now()
		post.PublishedAt = sql.NullTime{Time: now, Valid: true}
	}

	// Create post in database
	if err := s.postRepo.Create(ctx, post); err != nil {
		return nil, err
	}

	// Load author information
	post.Author = user

	s.logger.Info("Post created successfully",
		zap.String("post_id", post.ID.String()),
		zap.String("author_id", userID.String()),
		zap.String("title", post.Title))

	return post, nil
}

// UpdatePost updates an existing post
func (s *PostService) UpdatePost(ctx context.Context, userID uuid.UUID, postID uuid.UUID, req *models.PostUpdate) (*models.Post, error) {
	// Get existing post
	post, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return nil, ErrPostNotFound
	}

	// Check authorization
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	// User can edit if they're the author, editor, or admin
	canEdit := post.AuthorID == userID || user.CanModerate()
	if !canEdit {
		return nil, ErrUnauthorized
	}

	// Build update map
	updates := make(map[string]any)

	if req.Title != nil {
		updates["title"] = *req.Title
	}

	if req.Slug != nil {
		updates["slug"] = *req.Slug
	}

	if req.Excerpt != nil {
		updates["excerpt"] = *req.Excerpt
	}

	if req.Content != nil {
		updates["content"] = *req.Content
	}

	if req.FeaturedImageURL != nil {
		updates["featured_image_url"] = *req.FeaturedImageURL
	}

	if req.CategoryID != nil {
		updates["category_id"] = *req.CategoryID
	}

	if req.Status != nil {
		updates["status"] = *req.Status

		// Update published_at if changing to published
		if *req.Status == models.StatusPublished && post.Status != models.StatusPublished {
			updates["published_at"] = time.Now()
		}
	}

	if req.ShowStats != nil {
		updates["show_stats"] = *req.ShowStats
	}

	if req.AllowComments != nil {
		updates["allow_comments"] = *req.AllowComments
	}

	if req.IsFeatured != nil {
		updates["is_featured"] = *req.IsFeatured
	}

	if req.MetaTitle != nil {
		updates["meta_title"] = *req.MetaTitle
	}

	if req.MetaDescription != nil {
		updates["meta_description"] = *req.MetaDescription
	}

	if len(req.MetaKeywords) > 0 {
		updates["meta_keywords"] = req.MetaKeywords
	}

	// Update in database
	if err := s.postRepo.Update(ctx, postID, updates); err != nil {
		return nil, err
	}

	// Get updated post
	updatedPost, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return nil, err
	}

	s.logger.Info("Post updated successfully",
		zap.String("post_id", postID.String()),
		zap.String("user_id", userID.String()))

	return updatedPost, nil
}

// GetPost retrieves a post by ID
func (s *PostService) GetPost(ctx context.Context, postID uuid.UUID, userID *uuid.UUID) (*models.Post, error) {
	post, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return nil, ErrPostNotFound
	}

	// Check if user has liked the post
	if userID != nil {
		liked, _ := s.postRepo.HasUserLiked(ctx, postID, *userID)
		post.IsLikedByUser = liked
	}

	return post, nil
}

// GetPostBySlug retrieves a post by slug
func (s *PostService) GetPostBySlug(ctx context.Context, slug string, userID *uuid.UUID, sessionID string) (*models.Post, error) {
	post, err := s.postRepo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, ErrPostNotFound
	}

	// Increment view count asynchronously
	go func() {
		ctx := context.Background()
		if err := s.postRepo.IncrementView(ctx, post.ID, userID, sessionID); err != nil {
			s.logger.Error("Failed to increment view count",
				zap.String("post_id", post.ID.String()),
				zap.Error(err))
		}
	}()

	// Check if user has liked the post
	if userID != nil {
		liked, _ := s.postRepo.HasUserLiked(ctx, post.ID, *userID)
		post.IsLikedByUser = liked
	}

	// Load author information
	if post.AuthorID != uuid.Nil {
		author, err := s.userRepo.GetByID(ctx, post.AuthorID)
		if err == nil {
			post.Author = author
		}
	}

	return post, nil
}

// ListPosts retrieves posts with filters
func (s *PostService) ListPosts(ctx context.Context, filters *models.PostFilters, page, perPage int, userID *uuid.UUID) ([]*models.Post, *repository.Pagination, error) {
	// Set default filters
	if filters.Status == "" {
		filters.Status = models.StatusPublished
	}

	if filters.OrderBy == "" {
		filters.OrderBy = "published_at"
	}

	if filters.Order == "" {
		filters.Order = "desc"
	}

	// Create pagination
	pagination := repository.NewPagination(page, perPage)

	// Get posts
	posts, err := s.postRepo.List(ctx, filters, pagination)
	if err != nil {
		return nil, nil, err
	}

	// Check likes for authenticated user
	if userID != nil && len(posts) > 0 {
		postIDs := make([]uuid.UUID, len(posts))
		for i, post := range posts {
			postIDs[i] = post.ID
		}

		// Get likes in batch
		likedPosts, _ := s.postRepo.GetUserLikedPosts(ctx, *userID, postIDs)
		likedMap := make(map[uuid.UUID]bool)
		for _, id := range likedPosts {
			likedMap[id] = true
		}

		for _, post := range posts {
			post.IsLikedByUser = likedMap[post.ID]
		}
	}

	// Load authors in batch
	authorIDs := make([]uuid.UUID, 0, len(posts))
	uniqueAuthors := make(map[uuid.UUID]bool)
	for _, post := range posts {
		if !uniqueAuthors[post.AuthorID] {
			authorIDs = append(authorIDs, post.AuthorID)
			uniqueAuthors[post.AuthorID] = true
		}
	}

	if len(authorIDs) > 0 {
		authors, err := s.userRepo.GetByIDs(ctx, authorIDs)
		if err == nil {
			authorMap := make(map[uuid.UUID]*models.User)
			for _, author := range authors {
				authorMap[author.ID] = author
			}

			for _, post := range posts {
				if author, ok := authorMap[post.AuthorID]; ok {
					post.Author = author
				}
			}
		}
	}

	return posts, pagination, nil
}

// GetTrendingPosts retrieves trending posts
func (s *PostService) GetTrendingPosts(ctx context.Context, limit int, userID *uuid.UUID) ([]*models.Post, error) {
	posts, err := s.postRepo.GetTrending(ctx, limit)
	if err != nil {
		return nil, err
	}

	// Check likes and load authors similar to ListPosts
	if userID != nil && len(posts) > 0 {
		postIDs := make([]uuid.UUID, len(posts))
		for i, post := range posts {
			postIDs[i] = post.ID
		}

		likedPosts, _ := s.postRepo.GetUserLikedPosts(ctx, *userID, postIDs)
		likedMap := make(map[uuid.UUID]bool)
		for _, id := range likedPosts {
			likedMap[id] = true
		}

		for _, post := range posts {
			post.IsLikedByUser = likedMap[post.ID]
		}
	}

	return posts, nil
}

// ToggleLike handles liking/unliking a post
func (s *PostService) ToggleLike(ctx context.Context, postID, userID uuid.UUID) (bool, error) {
	// Check if post exists
	_, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return false, ErrPostNotFound
	}

	// Toggle like
	liked, err := s.postRepo.ToggleLike(ctx, postID, userID)
	if err != nil {
		return false, err
	}

	s.logger.Info("Post like toggled",
		zap.String("post_id", postID.String()),
		zap.String("user_id", userID.String()),
		zap.Bool("liked", liked))

	return liked, nil
}

// DeletePost soft deletes a post
func (s *PostService) DeletePost(ctx context.Context, userID, postID uuid.UUID) error {
	// Get post
	post, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return ErrPostNotFound
	}

	// Check authorization
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	// User can delete if they're the author or admin
	canDelete := post.AuthorID == userID || user.IsAdmin()
	if !canDelete {
		return ErrUnauthorized
	}

	// Delete post
	if err := s.postRepo.Delete(ctx, postID); err != nil {
		return err
	}

	s.logger.Info("Post deleted",
		zap.String("post_id", postID.String()),
		zap.String("user_id", userID.String()))

	return nil
}

// GetPostStats retrieves detailed statistics for a post
func (s *PostService) GetPostStats(ctx context.Context, postID uuid.UUID, userID uuid.UUID) (*models.PostStats, error) {
	// Get post
	post, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return nil, ErrPostNotFound
	}

	// Check authorization - only author or admin can view detailed stats
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if post.AuthorID != userID && !user.IsAdmin() {
		return nil, ErrUnauthorized
	}

	// Get stats from database
	stats, err := s.postRepo.GetPostStats(ctx, postID)
	if err != nil {
		return nil, err
	}

	return stats, nil
}

// RecordView explicitly records a view (mainly for analytics)
func (s *PostService) RecordView(ctx context.Context, postID uuid.UUID, userID *uuid.UUID, sessionID string) error {
	// Check if post exists
	_, err := s.postRepo.GetByID(ctx, postID)
	if err != nil {
		return ErrPostNotFound
	}

	// Record view
	return s.postRepo.IncrementView(ctx, postID, userID, sessionID)
}
