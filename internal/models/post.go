package models

import (
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// Post statuses
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"
)

// Post represents a blog post/article
type Post struct {
	ID               uuid.UUID      `db:"id" json:"id"`
	AuthorID         uuid.UUID      `db:"author_id" json:"author_id"`
	Title            string         `db:"title" json:"title" validate:"required,min=1,max=500"`
	Slug             string         `db:"slug" json:"slug" validate:"required,max=500"`
	Excerpt          sql.NullString `db:"excerpt" json:"excerpt"`
	Content          string         `db:"content" json:"content" validate:"required"`
	FeaturedImageURL sql.NullString `db:"featured_image_url" json:"featured_image_url"`
	CategoryID       uuid.NullUUID  `db:"category_id" json:"category_id"`
	Status           string         `db:"status" json:"status"`
	ViewCount        int64          `db:"view_count" json:"view_count"`
	LikeCount        int64          `db:"like_count" json:"like_count"`
	CommentCount     int64          `db:"comment_count" json:"comment_count"`
	ShareCount       int64          `db:"share_count" json:"share_count"`
	ShowStats        bool           `db:"show_stats" json:"show_stats"`
	AllowComments    bool           `db:"allow_comments" json:"allow_comments"`
	IsFeatured       bool           `db:"is_featured" json:"is_featured"`
	MetaTitle        sql.NullString `db:"meta_title" json:"meta_title"`
	MetaDescription  sql.NullString `db:"meta_description" json:"meta_description"`
	MetaKeywords     pq.StringArray `db:"meta_keywords" json:"meta_keywords,omitempty"`
	PublishedAt      sql.NullTime   `db:"published_at" json:"published_at"`
	CreatedAt        time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt        time.Time      `db:"updated_at" json:"updated_at"`

	// Joined fields
	Author        *User     `db:"-" json:"author,omitempty"`
	Category      *Category `db:"-" json:"category,omitempty"`
	IsLikedByUser bool      `db:"-" json:"is_liked_by_user,omitempty"`
}

// Category represents a post category
type Category struct {
	ID          uuid.UUID      `db:"id" json:"id"`
	Name        string         `db:"name" json:"name" validate:"required,min=1,max=100"`
	Slug        string         `db:"slug" json:"slug" validate:"required,max=100"`
	Description sql.NullString `db:"description" json:"description"`
	ParentID    uuid.NullUUID  `db:"parent_id" json:"parent_id"`
	IsActive    bool           `db:"is_active" json:"is_active"`
	CreatedAt   time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time      `db:"updated_at" json:"updated_at"`
}

// PostCreate for creating new posts
type PostCreate struct {
	Title            string     `json:"title" validate:"required,min=1,max=500"`
	Slug             string     `json:"slug,omitempty"`
	Excerpt          string     `json:"excerpt,omitempty"`
	Content          string     `json:"content" validate:"required"`
	FeaturedImageURL string     `json:"featured_image_url,omitempty" validate:"omitempty,url"`
	CategoryID       *uuid.UUID `json:"category_id,omitempty"`
	Status           string     `json:"status,omitempty" validate:"omitempty,oneof=draft published"`
	ShowStats        *bool      `json:"show_stats,omitempty"`
	AllowComments    *bool      `json:"allow_comments,omitempty"`
	IsFeatured       *bool      `json:"is_featured,omitempty"`
	MetaTitle        string     `json:"meta_title,omitempty"`
	MetaDescription  string     `json:"meta_description,omitempty"`
	MetaKeywords     []string   `json:"meta_keywords,omitempty"`
}

// PostUpdate for updating posts
type PostUpdate struct {
	Title            *string    `json:"title,omitempty" validate:"omitempty,min=1,max=500"`
	Slug             *string    `json:"slug,omitempty"`
	Excerpt          *string    `json:"excerpt,omitempty"`
	Content          *string    `json:"content,omitempty"`
	FeaturedImageURL *string    `json:"featured_image_url,omitempty" validate:"omitempty,url"`
	CategoryID       *uuid.UUID `json:"category_id,omitempty"`
	Status           *string    `json:"status,omitempty" validate:"omitempty,oneof=draft published archived"`
	ShowStats        *bool      `json:"show_stats,omitempty"`
	AllowComments    *bool      `json:"allow_comments,omitempty"`
	IsFeatured       *bool      `json:"is_featured,omitempty"`
	MetaTitle        *string    `json:"meta_title,omitempty"`
	MetaDescription  *string    `json:"meta_description,omitempty"`
	MetaKeywords     []string   `json:"meta_keywords,omitempty"`
}

// PostFilters for searching/filtering posts
type PostFilters struct {
	Query      string     `json:"q,omitempty"`
	AuthorID   *uuid.UUID `json:"author_id,omitempty"`
	CategoryID *uuid.UUID `json:"category_id,omitempty"`
	Status     string     `json:"status,omitempty"`
	IsFeatured *bool      `json:"is_featured,omitempty"`
	FromDate   *time.Time `json:"from_date,omitempty"`
	ToDate     *time.Time `json:"to_date,omitempty"`
	OrderBy    string     `json:"order_by,omitempty"` // published_at, view_count, like_count
	Order      string     `json:"order,omitempty"`    // asc, desc
	Limit      int        `json:"limit,omitempty"`
	Offset     int        `json:"offset,omitempty"`
}

// PostResponse is the public representation
type PostResponse struct {
	ID               uuid.UUID         `json:"id"`
	Title            string            `json:"title"`
	Slug             string            `json:"slug"`
	Excerpt          string            `json:"excerpt,omitempty"`
	Content          string            `json:"content,omitempty"`
	FeaturedImageURL string            `json:"featured_image_url,omitempty"`
	Status           string            `json:"status"`
	ViewCount        int64             `json:"view_count,omitempty"`
	LikeCount        int64             `json:"like_count,omitempty"`
	CommentCount     int64             `json:"comment_count,omitempty"`
	ShareCount       int64             `json:"share_count,omitempty"`
	ShowStats        bool              `json:"show_stats"`
	AllowComments    bool              `json:"allow_comments"`
	IsFeatured       bool              `json:"is_featured"`
	PublishedAt      *time.Time        `json:"published_at,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	Author           *UserResponse     `json:"author,omitempty"`
	Category         *CategoryResponse `json:"category,omitempty"`
	IsLikedByUser    bool              `json:"is_liked_by_user,omitempty"`
	ReadingTime      int               `json:"reading_time_minutes"`
}

// CategoryResponse is the public representation
type CategoryResponse struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description,omitempty"`
}

// CategoryCreate for creating new categories
type CategoryCreate struct {
	Name        string     `json:"name" validate:"required,min=1,max=100"`
	Slug        string     `json:"slug,omitempty"`
	Description string     `json:"description,omitempty"`
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
}

// CategoryUpdate for updating categories
type CategoryUpdate struct {
	Name        *string    `json:"name,omitempty" validate:"omitempty,min=1,max=100"`
	Slug        *string    `json:"slug,omitempty"`
	Description *string    `json:"description,omitempty"`
	ParentID    *uuid.UUID `json:"parent_id,omitempty"`
	IsActive    *bool      `json:"is_active,omitempty"`
}

// GenerateSlug creates a URL-friendly slug from title
func GenerateSlug(title string) string {
	slug := strings.ToLower(title)
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = strings.ReplaceAll(slug, "?", "")
	slug = strings.ReplaceAll(slug, "!", "")
	slug = strings.ReplaceAll(slug, ",", "")
	slug = strings.ReplaceAll(slug, ".", "")
	slug = strings.ReplaceAll(slug, "'", "")
	slug = strings.ReplaceAll(slug, "\"", "")
	slug = strings.ReplaceAll(slug, "&", "and")
	// Remove multiple dashes
	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}
	// Trim dashes from beginning and end
	slug = strings.Trim(slug, "-")

	// Add timestamp to ensure uniqueness
	slug = slug + "-" + time.Now().Format("20060102150405")

	return slug
}

// CalculateReadingTime estimates reading time in minutes
func CalculateReadingTime(content string) int {
	wordsPerMinute := 200
	words := len(strings.Fields(content))
	minutes := max(words/wordsPerMinute, 1)
	return minutes
}

// ToResponse converts Post to PostResponse
func (p *Post) ToResponse(includeContent bool) PostResponse {
	resp := PostResponse{
		ID:            p.ID,
		Title:         p.Title,
		Slug:          p.Slug,
		Status:        p.Status,
		ShowStats:     p.ShowStats,
		AllowComments: p.AllowComments,
		IsFeatured:    p.IsFeatured,
		CreatedAt:     p.CreatedAt,
		UpdatedAt:     p.UpdatedAt,
		IsLikedByUser: p.IsLikedByUser,
	}

	if includeContent {
		resp.Content = p.Content
		resp.ReadingTime = CalculateReadingTime(p.Content)
	}

	if p.ShowStats {
		resp.ViewCount = p.ViewCount
		resp.LikeCount = p.LikeCount
		resp.CommentCount = p.CommentCount
		resp.ShareCount = p.ShareCount
	}

	if p.Excerpt.Valid {
		resp.Excerpt = p.Excerpt.String
	}

	if p.FeaturedImageURL.Valid {
		resp.FeaturedImageURL = p.FeaturedImageURL.String
	}

	if p.PublishedAt.Valid {
		resp.PublishedAt = &p.PublishedAt.Time
	}

	if p.Author != nil {
		authorResp := p.Author.ToResponse(false)
		resp.Author = &authorResp
	}

	if p.Category != nil {
		resp.Category = &CategoryResponse{
			ID:   p.Category.ID,
			Name: p.Category.Name,
			Slug: p.Category.Slug,
		}
		if p.Category.Description.Valid {
			resp.Category.Description = p.Category.Description.String
		}
	}

	return resp
}

// ToResponse converts Category to CategoryResponse
func (c *Category) ToResponse() CategoryResponse {
	resp := CategoryResponse{
		ID:   c.ID,
		Name: c.Name,
		Slug: c.Slug,
	}

	if c.Description.Valid {
		resp.Description = c.Description.String
	}

	return resp
}
