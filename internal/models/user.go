package models

import (
	"database/sql"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// User roles
const (
	RoleReader = "reader"
	RoleAuthor = "author"
	RoleEditor = "editor"
	RoleAdmin  = "admin"
)

// User represents a user in the system
type User struct {
	ID                  uuid.UUID      `db:"id" json:"id"`
	Email               string         `db:"email" json:"email" validate:"required,email,max=255"`
	Username            string         `db:"username" json:"username" validate:"required,min=3,max=100"`
	PasswordHash        string         `db:"password_hash" json:"-"`
	FullName            sql.NullString `db:"full_name" json:"full_name"`
	Bio                 sql.NullString `db:"bio" json:"bio"`
	AvatarURL           sql.NullString `db:"avatar_url" json:"avatar_url"`
	Role                string         `db:"role" json:"role"`
	IsActive            bool           `db:"is_active" json:"is_active"`
	IsVerified          bool           `db:"is_verified" json:"is_verified"`
	VerificationToken   sql.NullString `db:"verification_token" json:"-"`
	ResetToken          sql.NullString `db:"reset_token" json:"-"`
	ResetTokenExpiresAt sql.NullTime   `db:"reset_token_expires_at" json:"-"`
	LastLoginAt         sql.NullTime   `db:"last_login_at" json:"last_login_at"`
	CreatedAt           time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt           time.Time      `db:"updated_at" json:"updated_at"`
}

// UserRegistration for new user signup
type UserRegistration struct {
	Email    string `json:"email" validate:"required,email,max=255"`
	Username string `json:"username" validate:"required,min=3,max=100,alphanum"`
	Password string `json:"password" validate:"required,min=8,max=100"`
	FullName string `json:"full_name,omitempty" validate:"max=255"`
}

// UserLogin for authentication
type UserLogin struct {
	EmailOrUsername string `json:"email_or_username" validate:"required"`
	Password        string `json:"password" validate:"required"`
}

// UserUpdate for profile updates
type UserUpdate struct {
	FullName  *string `json:"full_name,omitempty" validate:"omitempty,max=255"`
	Bio       *string `json:"bio,omitempty"`
	AvatarURL *string `json:"avatar_url,omitempty" validate:"omitempty,url"`
}

// UserResponse is the public representation of a user
type UserResponse struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email,omitempty"`
	Username    string     `json:"username"`
	FullName    string     `json:"full_name,omitempty"`
	Bio         string     `json:"bio,omitempty"`
	AvatarURL   string     `json:"avatar_url,omitempty"`
	Role        string     `json:"role"`
	IsVerified  bool       `json:"is_verified"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// HashPassword hashes the password using bcrypt
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

// CheckPasswordHash compares password with hash
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// ToResponse converts User to UserResponse
func (u *User) ToResponse(includeEmail bool) UserResponse {
	resp := UserResponse{
		ID:         u.ID,
		Username:   u.Username,
		Role:       u.Role,
		IsVerified: u.IsVerified,
		CreatedAt:  u.CreatedAt,
	}

	if includeEmail {
		resp.Email = u.Email
	}

	if u.FullName.Valid {
		resp.FullName = u.FullName.String
	}

	if u.Bio.Valid {
		resp.Bio = u.Bio.String
	}

	if u.AvatarURL.Valid {
		resp.AvatarURL = u.AvatarURL.String
	}

	if u.LastLoginAt.Valid {
		resp.LastLoginAt = &u.LastLoginAt.Time
	}

	return resp
}

// CanWrite checks if user can create/edit posts
func (u *User) CanWrite() bool {
	return u.Role == RoleAuthor || u.Role == RoleEditor || u.Role == RoleAdmin
}

// CanModerate checks if user can moderate content
func (u *User) CanModerate() bool {
	return u.Role == RoleEditor || u.Role == RoleAdmin
}

// IsAdmin checks if user is admin
func (u *User) IsAdmin() bool {
	return u.Role == RoleAdmin
}
