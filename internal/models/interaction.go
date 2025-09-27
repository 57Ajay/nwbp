package models

import (
	"database/sql"
	"time"

	"github.com/google/uuid"
)

// PostLike represents a like on a post
type PostLike struct {
	ID        uuid.UUID `db:"id" json:"id"`
	PostID    uuid.UUID `db:"post_id" json:"post_id"`
	UserID    uuid.UUID `db:"user_id" json:"user_id"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// PostView represents a view on a post
type PostView struct {
	ID        uuid.UUID      `db:"id" json:"id"`
	PostID    uuid.UUID      `db:"post_id" json:"post_id"`
	UserID    uuid.NullUUID  `db:"user_id" json:"user_id"`
	IPAddress sql.NullString `db:"ip_address" json:"ip_address"`
	UserAgent sql.NullString `db:"user_agent" json:"user_agent"`
	Referrer  sql.NullString `db:"referrer" json:"referrer"`
	SessionID string         `db:"session_id" json:"session_id"`
	ViewedAt  time.Time      `db:"viewed_at" json:"viewed_at"`
}

// Comment represents a comment on a post
type Comment struct {
	ID        uuid.UUID     `db:"id" json:"id"`
	PostID    uuid.UUID     `db:"post_id" json:"post_id" validate:"required"`
	UserID    uuid.UUID     `db:"user_id" json:"user_id" validate:"required"`
	ParentID  uuid.NullUUID `db:"parent_id" json:"parent_id"`
	Content   string        `db:"content" json:"content" validate:"required,min=1,max=5000"`
	IsEdited  bool          `db:"is_edited" json:"is_edited"`
	IsDeleted bool          `db:"is_deleted" json:"is_deleted"`
	LikeCount int           `db:"like_count" json:"like_count"`
	CreatedAt time.Time     `db:"created_at" json:"created_at"`
	UpdatedAt time.Time     `db:"updated_at" json:"updated_at"`

	// Joined fields
	User    *User      `db:"-" json:"user,omitempty"`
	Replies []*Comment `db:"-" json:"replies,omitempty"`
	IsLiked bool       `db:"-" json:"is_liked,omitempty"`
}

// CommentLike represents a like on a comment
type CommentLike struct {
	ID        uuid.UUID `db:"id" json:"id"`
	CommentID uuid.UUID `db:"comment_id" json:"comment_id"`
	UserID    uuid.UUID `db:"user_id" json:"user_id"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// CommentCreate for creating new comments
type CommentCreate struct {
	PostID   uuid.UUID  `json:"post_id" validate:"required"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
	Content  string     `json:"content" validate:"required,min=1,max=5000"`
}

// CommentUpdate for updating comments
type CommentUpdate struct {
	Content string `json:"content" validate:"required,min=1,max=5000"`
}

// CommentResponse is the public representation
type CommentResponse struct {
	ID        uuid.UUID          `json:"id"`
	PostID    uuid.UUID          `json:"post_id"`
	Content   string             `json:"content"`
	IsEdited  bool               `json:"is_edited"`
	LikeCount int                `json:"like_count,omitempty"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
	User      *UserResponse      `json:"user"`
	Replies   []*CommentResponse `json:"replies,omitempty"`
	IsLiked   bool               `json:"is_liked,omitempty"`
}

// ToResponse converts Comment to CommentResponse
func (c *Comment) ToResponse() CommentResponse {
	resp := CommentResponse{
		ID:        c.ID,
		PostID:    c.PostID,
		Content:   c.Content,
		IsEdited:  c.IsEdited,
		LikeCount: c.LikeCount,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
		IsLiked:   c.IsLiked,
	}

	if c.User != nil {
		userResp := c.User.ToResponse(false)
		resp.User = &userResp
	}

	// removed from below line c.Replies != nil &&
	if len(c.Replies) > 0 {
		resp.Replies = make([]*CommentResponse, 0, len(c.Replies))
		for _, reply := range c.Replies {
			replyResp := reply.ToResponse()
			resp.Replies = append(resp.Replies, &replyResp)
		}
	}

	return resp
}

// PostStats represents aggregated statistics for a post
type PostStats struct {
	PostID       uuid.UUID `json:"post_id"`
	ViewCount    int64     `json:"view_count"`
	LikeCount    int64     `json:"like_count"`
	CommentCount int64     `json:"comment_count"`
	ShareCount   int64     `json:"share_count"`

	// Time-based stats
	ViewsToday     int64 `json:"views_today"`
	ViewsThisWeek  int64 `json:"views_this_week"`
	ViewsThisMonth int64 `json:"views_this_month"`

	// User engagement
	UniqueViewers int64 `json:"unique_viewers"`
	AvgReadTime   int   `json:"avg_read_time_seconds"`
}

// Analytics represents site-wide analytics
type Analytics struct {
	TotalPosts     int64           `json:"total_posts"`
	TotalUsers     int64           `json:"total_users"`
	TotalViews     int64           `json:"total_views"`
	TotalLikes     int64           `json:"total_likes"`
	TotalComments  int64           `json:"total_comments"`
	TopCategories  []CategoryStats `json:"top_categories"`
	TopAuthors     []AuthorStats   `json:"top_authors"`
	RecentActivity []ActivityItem  `json:"recent_activity"`
}

// CategoryStats represents statistics for a category
type CategoryStats struct {
	CategoryID   uuid.UUID `json:"category_id"`
	CategoryName string    `json:"category_name"`
	PostCount    int64     `json:"post_count"`
	ViewCount    int64     `json:"view_count"`
}

// AuthorStats represents statistics for an author
type AuthorStats struct {
	AuthorID     uuid.UUID `json:"author_id"`
	AuthorName   string    `json:"author_name"`
	PostCount    int64     `json:"post_count"`
	ViewCount    int64     `json:"view_count"`
	LikeCount    int64     `json:"like_count"`
	CommentCount int64     `json:"comment_count"`
}

// ActivityItem represents a recent activity
type ActivityItem struct {
	Type      string    `json:"type"` // post_created, comment_added, user_joined
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
	UserID    uuid.UUID `json:"user_id,omitempty"`
	PostID    uuid.UUID `json:"post_id,omitempty"`
}
