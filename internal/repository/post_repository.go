package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/models"
)

type PostRepository struct {
	*Repository
}

func NewPostRepository(db *sqlx.DB, redis *redis.Client, logger *zap.Logger) *PostRepository {
	return &PostRepository{
		Repository: NewRepository(db, redis, logger),
	}
}

// Create creates a new post
func (pr *PostRepository) Create(ctx context.Context, post *models.Post) error {
	query := `
		INSERT INTO posts (
			author_id, title, slug, excerpt, content,
			featured_image_url, category_id, status,
			show_stats, allow_comments, is_featured,
			meta_title, meta_description, meta_keywords,
			published_at
		) VALUES (
			:author_id, :title, :slug, :excerpt, :content,
			:featured_image_url, :category_id, :status,
			:show_stats, :allow_comments, :is_featured,
			:meta_title, :meta_description, :meta_keywords,
			:published_at
		) RETURNING id, created_at, updated_at`

	stmt, err := pr.db.PrepareNamedContext(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to prepare statement: %w", err)
	}
	defer stmt.Close()

	err = stmt.QueryRowContext(ctx, post).Scan(&post.ID, &post.CreatedAt, &post.UpdatedAt)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23505" {
			return fmt.Errorf("slug already exists")
		}
		return fmt.Errorf("failed to create post: %w", err)
	}

	// Invalidate cache
	_ = pr.InvalidateCachePattern(ctx, "posts:*")

	return nil
}

// GetByID retrieves a post by ID with caching
func (pr *PostRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.Post, error) {
	cacheKey := fmt.Sprintf("post:%s", id)

	// Try cache first
	cached, err := pr.GetCache(ctx, cacheKey)
	if err == nil && cached != "" {
		var post models.Post
		if err := json.Unmarshal([]byte(cached), &post); err == nil {
			return &post, nil
		}
	}

	// Query database
	query := `
		SELECT
			p.*,
			u.id as "author.id",
			u.username as "author.username",
			u.full_name as "author.full_name",
			u.avatar_url as "author.avatar_url",
			c.id as "category.id",
			c.name as "category.name",
			c.slug as "category.slug"
		FROM posts p
		LEFT JOIN users u ON p.author_id = u.id
		LEFT JOIN categories c ON p.category_id = c.id
		WHERE p.id = $1`

	var post models.Post
	var author models.User
	var category models.Category

	row := pr.db.QueryRowContext(ctx, query, id)
	err = row.Scan(
		&post.ID, &post.AuthorID, &post.Title, &post.Slug,
		&post.Excerpt, &post.Content, &post.FeaturedImageURL,
		&post.CategoryID, &post.Status,
		&post.ViewCount, &post.LikeCount, &post.CommentCount, &post.ShareCount,
		&post.ShowStats, &post.AllowComments, &post.IsFeatured,
		&post.MetaTitle, &post.MetaDescription, &post.MetaKeywords,
		&post.PublishedAt, &post.CreatedAt, &post.UpdatedAt,
		&author.ID, &author.Username, &author.FullName, &author.AvatarURL,
		&category.ID, &category.Name, &category.Slug,
	)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("post not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get post: %w", err)
	}

	post.Author = &author
	post.Category = &category

	// Cache the result
	if data, err := json.Marshal(post); err == nil {
		_ = pr.SetCache(ctx, cacheKey, data, 5*time.Minute)
	}

	return &post, nil
}

// GetBySlug retrieves a post by slug
func (pr *PostRepository) GetBySlug(ctx context.Context, slug string) (*models.Post, error) {
	query := `
		SELECT p.* FROM posts p
		WHERE p.slug = $1 AND p.status = 'published'`

	var post models.Post
	err := pr.db.GetContext(ctx, &post, query, slug)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("post not found")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get post by slug: %w", err)
	}

	return &post, nil
}

// Update updates a post
func (pr *PostRepository) Update(ctx context.Context, id uuid.UUID, updates map[string]any) error {
	// Build dynamic update query
	setClause := ""
	args := []any{id}
	argCount := 1

	for key, value := range updates {
		if setClause != "" {
			setClause += ", "
		}
		argCount++
		setClause += fmt.Sprintf("%s = $%d", key, argCount)
		args = append(args, value)
	}

	query := fmt.Sprintf(`
		UPDATE posts
		SET %s, updated_at = NOW()
		WHERE id = $1`, setClause)

	result, err := pr.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to update post: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("post not found")
	}

	// Invalidate cache
	_ = pr.DeleteCache(ctx, fmt.Sprintf("post:%s", id))
	_ = pr.InvalidateCachePattern(ctx, "posts:*")

	return nil
}

// Delete soft deletes a post
func (pr *PostRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE posts SET status = 'archived', updated_at = NOW() WHERE id = $1`

	result, err := pr.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete post: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("post not found")
	}

	// Invalidate cache
	_ = pr.DeleteCache(ctx, fmt.Sprintf("post:%s", id))
	_ = pr.InvalidateCachePattern(ctx, "posts:*")

	return nil
}

// List retrieves posts with filters and pagination
func (pr *PostRepository) List(ctx context.Context, filters *models.PostFilters, pagination *Pagination) ([]*models.Post, error) {
	// Build cache key from filters
	cacheKey := fmt.Sprintf("posts:list:%v:%d:%d", filters, pagination.Page, pagination.PerPage)

	// Try cache
	cached, err := pr.GetCache(ctx, cacheKey)
	if err == nil && cached != "" {
		var posts []*models.Post
		if err := json.Unmarshal([]byte(cached), &posts); err == nil {
			return posts, nil
		}
	}

	// Build query
	query := `
		SELECT p.*, COUNT(*) OVER() as total_count
		FROM posts p
		WHERE 1=1`

	args := []any{}
	argCount := 0

	// Add filters
	if filters.Status != "" {
		argCount++
		query += fmt.Sprintf(" AND p.status = $%d", argCount)
		args = append(args, filters.Status)
	}

	if filters.AuthorID != nil {
		argCount++
		query += fmt.Sprintf(" AND p.author_id = $%d", argCount)
		args = append(args, *filters.AuthorID)
	}

	if filters.CategoryID != nil {
		argCount++
		query += fmt.Sprintf(" AND p.category_id = $%d", argCount)
		args = append(args, *filters.CategoryID)
	}

	if filters.IsFeatured != nil {
		argCount++
		query += fmt.Sprintf(" AND p.is_featured = $%d", argCount)
		args = append(args, *filters.IsFeatured)
	}

	if filters.Query != "" {
		argCount++
		query += fmt.Sprintf(" AND (p.title ILIKE $%d OR p.content ILIKE $%d)", argCount, argCount)
		args = append(args, "%"+filters.Query+"%")
	}

	// Add ordering
	orderBy := "p.published_at"
	if filters.OrderBy != "" {
		orderBy = "p." + filters.OrderBy
	}

	order := "DESC"
	if filters.Order == "asc" {
		order = "ASC"
	}

	query += fmt.Sprintf(" ORDER BY %s %s", orderBy, order)

	// Add pagination
	argCount++
	query += fmt.Sprintf(" LIMIT $%d", argCount)
	args = append(args, pagination.GetLimit())

	argCount++
	query += fmt.Sprintf(" OFFSET $%d", argCount)
	args = append(args, pagination.GetOffset())

	// Execute query
	rows, err := pr.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list posts: %w", err)
	}
	defer rows.Close()

	var posts []*models.Post
	var totalCount int

	for rows.Next() {
		var post models.Post
		err := rows.Scan(
			&post.ID, &post.AuthorID, &post.Title, &post.Slug,
			&post.Excerpt, &post.Content, &post.FeaturedImageURL,
			&post.CategoryID, &post.Status,
			&post.ViewCount, &post.LikeCount, &post.CommentCount, &post.ShareCount,
			&post.ShowStats, &post.AllowComments, &post.IsFeatured,
			&post.MetaTitle, &post.MetaDescription, &post.MetaKeywords,
			&post.PublishedAt, &post.CreatedAt, &post.UpdatedAt,
			&totalCount,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan post: %w", err)
		}
		posts = append(posts, &post)
	}

	// Set pagination total
	pagination.SetTotal(totalCount)

	// Cache the results
	if data, err := json.Marshal(posts); err == nil {
		_ = pr.SetCache(ctx, cacheKey, data, 1*time.Minute)
	}

	return posts, nil
}

// IncrementView atomically increments view count (handles race conditions)
func (pr *PostRepository) IncrementView(ctx context.Context, postID uuid.UUID, userID *uuid.UUID, sessionID string) error {
	// Use Redis to prevent duplicate views
	viewKey := fmt.Sprintf("view:%s:%s", postID, sessionID)
	if userID != nil {
		viewKey = fmt.Sprintf("view:%s:%s", postID, *userID)
	}

	// Check if already viewed in the last hour
	exists, err := pr.redis.Exists(ctx, viewKey).Result()
	if err != nil {
		return err
	}

	if exists > 0 {
		return nil // Already viewed recently
	}

	// Use database function to increment atomically
	query := `SELECT increment_post_counter($1, 'view_count', 1)`
	if _, err := pr.db.ExecContext(ctx, query, postID); err != nil {
		return fmt.Errorf("failed to increment view count: %w", err)
	}

	// Mark as viewed in Redis with 1 hour expiration
	_ = pr.SetCache(ctx, viewKey, "1", 1*time.Hour)

	// Also record in post_views table for analytics
	insertQuery := `
		INSERT INTO post_views (post_id, user_id, session_id)
		VALUES ($1, $2, $3)`

	_, _ = pr.db.ExecContext(ctx, insertQuery, postID, userID, sessionID)

	return nil
}

// ToggleLike handles like/unlike with race condition prevention
func (pr *PostRepository) ToggleLike(ctx context.Context, postID, userID uuid.UUID) (bool, error) {
	// Acquire distributed lock
	lockKey := fmt.Sprintf("like:%s:%s", postID, userID)
	acquired, err := pr.Lock(ctx, lockKey, 5*time.Second)
	if err != nil {
		return false, err
	}
	if !acquired {
		return false, fmt.Errorf("could not acquire lock")
	}
	defer pr.Unlock(ctx, lockKey)

	var liked bool
	err = pr.Transaction(ctx, func(tx *sqlx.Tx) error {
		// Check if already liked
		var exists bool
		checkQuery := `SELECT EXISTS(SELECT 1 FROM post_likes WHERE post_id = $1 AND user_id = $2)`
		if err := tx.GetContext(ctx, &exists, checkQuery, postID, userID); err != nil {
			return err
		}

		if exists {
			// Unlike
			deleteQuery := `DELETE FROM post_likes WHERE post_id = $1 AND user_id = $2`
			if _, err := tx.ExecContext(ctx, deleteQuery, postID, userID); err != nil {
				return err
			}

			// Decrement counter
			updateQuery := `UPDATE posts SET like_count = GREATEST(0, like_count - 1) WHERE id = $1`
			if _, err := tx.ExecContext(ctx, updateQuery, postID); err != nil {
				return err
			}

			liked = false
		} else {
			// Like
			insertQuery := `INSERT INTO post_likes (post_id, user_id) VALUES ($1, $2)`
			if _, err := tx.ExecContext(ctx, insertQuery, postID, userID); err != nil {
				return err
			}

			// Increment counter
			updateQuery := `UPDATE posts SET like_count = like_count + 1 WHERE id = $1`
			if _, err := tx.ExecContext(ctx, updateQuery, postID); err != nil {
				return err
			}

			liked = true
		}

		return nil
	})

	if err != nil {
		return false, fmt.Errorf("failed to toggle like: %w", err)
	}

	// Invalidate cache
	_ = pr.DeleteCache(ctx, fmt.Sprintf("post:%s", postID))

	return liked, nil
}

// GetTrending retrieves trending posts based on recent engagement
func (pr *PostRepository) GetTrending(ctx context.Context, limit int) ([]*models.Post, error) {
	cacheKey := fmt.Sprintf("posts:trending:%d", limit)

	// Try cache
	cached, err := pr.GetCache(ctx, cacheKey)
	if err == nil && cached != "" {
		var posts []*models.Post
		if err := json.Unmarshal([]byte(cached), &posts); err == nil {
			return posts, nil
		}
	}

	// Calculate trending score
	query := `
		SELECT p.*,
			   (p.view_count * 0.1 + p.like_count * 0.3 + p.comment_count * 0.5 + p.share_count * 0.1) /
			   GREATEST(1, EXTRACT(EPOCH FROM (NOW() - p.published_at))/3600) as trending_score
		FROM posts p
		WHERE p.status = 'published'
		  AND p.published_at > NOW() - INTERVAL '7 days'
		ORDER BY trending_score DESC
		LIMIT $1`

	var posts []*models.Post
	err = pr.db.SelectContext(ctx, &posts, query, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to get trending posts: %w", err)
	}

	// Cache for 10 minutes
	if data, err := json.Marshal(posts); err == nil {
		_ = pr.SetCache(ctx, cacheKey, data, 10*time.Minute)
	}

	return posts, nil
}

// HasUserLiked checks if a user has liked a post
func (pr *PostRepository) HasUserLiked(ctx context.Context, postID, userID uuid.UUID) (bool, error) {
	query := `SELECT EXISTS(SELECT 1 FROM post_likes WHERE post_id = $1 AND user_id = $2)`

	var exists bool
	err := pr.db.GetContext(ctx, &exists, query, postID, userID)
	return exists, err
}

// GetUserLikedPosts gets posts liked by a user from a list of post IDs
func (pr *PostRepository) GetUserLikedPosts(ctx context.Context, userID uuid.UUID, postIDs []uuid.UUID) ([]uuid.UUID, error) {
	if len(postIDs) == 0 {
		return []uuid.UUID{}, nil
	}

	query := `
		SELECT post_id
		FROM post_likes
		WHERE user_id = $1 AND post_id = ANY($2)`

	var likedIDs []uuid.UUID
	err := pr.db.SelectContext(ctx, &likedIDs, query, userID, pq.Array(postIDs))
	if err != nil {
		return nil, fmt.Errorf("failed to get user liked posts: %w", err)
	}

	return likedIDs, nil
}

// GetPostStats retrieves detailed statistics for a post
func (pr *PostRepository) GetPostStats(ctx context.Context, postID uuid.UUID) (*models.PostStats, error) {
	stats := &models.PostStats{PostID: postID}

	// Get basic stats from post table
	postQuery := `
		SELECT view_count, like_count, comment_count, share_count
		FROM posts WHERE id = $1`

	err := pr.db.GetContext(ctx, stats, postQuery, postID)
	if err != nil {
		return nil, fmt.Errorf("failed to get post stats: %w", err)
	}

	// Get time-based view stats
	viewStatsQuery := `
		SELECT
			COUNT(CASE WHEN viewed_at > NOW() - INTERVAL '1 day' THEN 1 END) as views_today,
			COUNT(CASE WHEN viewed_at > NOW() - INTERVAL '7 days' THEN 1 END) as views_this_week,
			COUNT(CASE WHEN viewed_at > NOW() - INTERVAL '30 days' THEN 1 END) as views_this_month,
			COUNT(DISTINCT COALESCE(user_id::text, session_id)) as unique_viewers
		FROM post_views
		WHERE post_id = $1`

	err = pr.db.QueryRowContext(ctx, viewStatsQuery, postID).Scan(
		&stats.ViewsToday, &stats.ViewsThisWeek, &stats.ViewsThisMonth, &stats.UniqueViewers,
	)
	if err != nil {
		// Don't fail if view stats are not available
		pr.Logger().Warn("Failed to get view stats", zap.Error(err))
	}

	return stats, nil
}
