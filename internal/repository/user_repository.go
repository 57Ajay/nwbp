package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/57ajay/nwbp/internal/models"
)

type UserRepository struct {
	*Repository
}

func NewUserRepository(db *sqlx.DB, redis *redis.Client, logger *zap.Logger) *UserRepository {
	return &UserRepository{
		Repository: NewRepository(db, redis, logger),
	}
}

// Create creates a new user
func (ur *UserRepository) Create(ctx context.Context, user *models.User) error {
	query := `
		INSERT INTO users (
			email, username, password_hash, full_name, bio, avatar_url,
			role, is_active, is_verified, verification_token
		) VALUES (
			:email, :username, :password_hash, :full_name, :bio, :avatar_url,
			:role, :is_active, :is_verified, :verification_token
		) RETURNING id, created_at, updated_at`

	stmt, err := ur.db.PrepareNamedContext(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to prepare statement: %w", err)
	}
	defer stmt.Close()

	err = stmt.QueryRowContext(ctx, user).Scan(&user.ID, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}

	return nil
}

// GetByID retrieves a user by ID
func (ur *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	query := `SELECT * FROM users WHERE id = $1`

	var user models.User
	err := ur.db.GetContext(ctx, &user, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("user not found")
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	return &user, nil
}

// GetByEmail retrieves a user by email
func (ur *UserRepository) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	query := `SELECT * FROM users WHERE email = $1`

	var user models.User
	err := ur.db.GetContext(ctx, &user, query, email)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("user not found")
		}
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}

	return &user, nil
}

// GetByUsername retrieves a user by username
func (ur *UserRepository) GetByUsername(ctx context.Context, username string) (*models.User, error) {
	query := `SELECT * FROM users WHERE username = $1`

	var user models.User
	err := ur.db.GetContext(ctx, &user, query, username)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("user not found")
		}
		return nil, fmt.Errorf("failed to get user by username: %w", err)
	}

	return &user, nil
}

// GetByEmailOrUsername retrieves a user by email or username
func (ur *UserRepository) GetByEmailOrUsername(ctx context.Context, identifier string) (*models.User, error) {
	query := `SELECT * FROM users WHERE email = $1 OR username = $1`

	var user models.User
	err := ur.db.GetContext(ctx, &user, query, identifier)
	if err != nil {
		return nil, err
	}

	return &user, nil
}

// EmailExists checks if an email already exists
func (ur *UserRepository) EmailExists(ctx context.Context, email string) (bool, error) {
	query := `SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)`

	var exists bool
	err := ur.db.GetContext(ctx, &exists, query, email)
	if err != nil {
		return false, fmt.Errorf("failed to check email existence: %w", err)
	}

	return exists, nil
}

// UsernameExists checks if a username already exists
func (ur *UserRepository) UsernameExists(ctx context.Context, username string) (bool, error) {
	query := `SELECT EXISTS(SELECT 1 FROM users WHERE username = $1)`

	var exists bool
	err := ur.db.GetContext(ctx, &exists, query, username)
	if err != nil {
		return false, fmt.Errorf("failed to check username existence: %w", err)
	}

	return exists, nil
}

// Update updates a user's profile
func (ur *UserRepository) Update(ctx context.Context, id uuid.UUID, updates map[string]any) error {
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
		UPDATE users
		SET %s, updated_at = NOW()
		WHERE id = $1`, setClause)

	result, err := ur.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("user not found")
	}

	// Invalidate cache
	_ = ur.DeleteCache(ctx, fmt.Sprintf("user:%s", id))

	return nil
}

// UpdateLastLogin updates the user's last login timestamp
func (ur *UserRepository) UpdateLastLogin(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE users SET last_login_at = NOW() WHERE id = $1`

	_, err := ur.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to update last login: %w", err)
	}

	return nil
}

// UpdatePassword updates the user's password
func (ur *UserRepository) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	query := `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`

	_, err := ur.db.ExecContext(ctx, query, id, passwordHash)
	if err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	return nil
}

// VerifyEmail marks a user's email as verified
func (ur *UserRepository) VerifyEmail(ctx context.Context, token string) (*models.User, error) {
	query := `
		UPDATE users
		SET is_verified = true,
			verification_token = NULL,
			updated_at = NOW()
		WHERE verification_token = $1 AND is_verified = false
		RETURNING *`

	var user models.User
	err := ur.db.GetContext(ctx, &user, query, token)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("invalid or expired verification token")
		}
		return nil, fmt.Errorf("failed to verify email: %w", err)
	}

	return &user, nil
}

// SetResetToken sets a password reset token for a user
func (ur *UserRepository) SetResetToken(ctx context.Context, email string, token string, expiresAt time.Time) error {
	query := `
		UPDATE users
		SET reset_token = $2,
			reset_token_expires_at = $3,
			updated_at = NOW()
		WHERE email = $1 AND is_active = true`

	result, err := ur.db.ExecContext(ctx, query, email, token, expiresAt)
	if err != nil {
		return fmt.Errorf("failed to set reset token: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("user not found or inactive")
	}

	return nil
}

// GetByResetToken retrieves a user by reset token
func (ur *UserRepository) GetByResetToken(ctx context.Context, token string) (*models.User, error) {
	query := `
		SELECT * FROM users
		WHERE reset_token = $1
		  AND reset_token_expires_at > NOW()
		  AND is_active = true`

	var user models.User
	err := ur.db.GetContext(ctx, &user, query, token)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("invalid or expired reset token")
		}
		return nil, fmt.Errorf("failed to get user by reset token: %w", err)
	}

	return &user, nil
}

// ClearResetToken clears the reset token after successful password reset
func (ur *UserRepository) ClearResetToken(ctx context.Context, id uuid.UUID) error {
	query := `
		UPDATE users
		SET reset_token = NULL,
			reset_token_expires_at = NULL,
			updated_at = NOW()
		WHERE id = $1`

	_, err := ur.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to clear reset token: %w", err)
	}

	return nil
}

// Delete soft deletes a user (deactivates)
func (ur *UserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE users SET is_active = false, updated_at = NOW() WHERE id = $1`

	result, err := ur.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete user: %w", err)
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("user not found")
	}

	// Invalidate cache
	_ = ur.DeleteCache(ctx, fmt.Sprintf("user:%s", id))

	return nil
}

// List retrieves users with pagination
func (ur *UserRepository) List(ctx context.Context, pagination *Pagination, role string, isActive *bool) ([]*models.User, error) {
	query := `
		SELECT *, COUNT(*) OVER() as total_count
		FROM users
		WHERE 1=1`

	args := []any{}
	argCount := 0

	if role != "" {
		argCount++
		query += fmt.Sprintf(" AND role = $%d", argCount)
		args = append(args, role)
	}

	if isActive != nil {
		argCount++
		query += fmt.Sprintf(" AND is_active = $%d", argCount)
		args = append(args, *isActive)
	}

	query += " ORDER BY created_at DESC"

	// Add pagination
	argCount++
	query += fmt.Sprintf(" LIMIT $%d", argCount)
	args = append(args, pagination.GetLimit())

	argCount++
	query += fmt.Sprintf(" OFFSET $%d", argCount)
	args = append(args, pagination.GetOffset())

	rows, err := ur.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list users: %w", err)
	}
	defer rows.Close()

	var users []*models.User
	var totalCount int

	for rows.Next() {
		var user models.User
		var count int

		// You'll need to scan all fields plus the count
		// This is simplified - in production, use sqlx.Select with struct tags
		err := rows.Scan(
			&user.ID, &user.Email, &user.Username, &user.PasswordHash,
			&user.FullName, &user.Bio, &user.AvatarURL,
			&user.Role, &user.IsActive, &user.IsVerified,
			&user.VerificationToken, &user.ResetToken, &user.ResetTokenExpiresAt,
			&user.LastLoginAt, &user.CreatedAt, &user.UpdatedAt,
			&count,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan user: %w", err)
		}

		users = append(users, &user)
		totalCount = count
	}

	pagination.SetTotal(totalCount)

	return users, nil
}

// GetAuthors retrieves users who can write posts
func (ur *UserRepository) GetAuthors(ctx context.Context) ([]*models.User, error) {
	query := `
		SELECT * FROM users
		WHERE role IN ('author', 'editor', 'admin')
		  AND is_active = true
		ORDER BY username ASC`

	var users []*models.User
	err := ur.db.SelectContext(ctx, &users, query)
	if err != nil {
		return nil, fmt.Errorf("failed to get authors: %w", err)
	}

	return users, nil
}

// GetByIDs retrieves multiple users by their IDs
func (ur *UserRepository) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*models.User, error) {
	if len(ids) == 0 {
		return []*models.User{}, nil
	}

	query := `SELECT * FROM users WHERE id = ANY($1)`

	var users []*models.User
	err := ur.db.SelectContext(ctx, &users, query, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("failed to get users by IDs: %w", err)
	}

	return users, nil
}
