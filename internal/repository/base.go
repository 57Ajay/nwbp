package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// Repository is the base repository with common methods
type Repository struct {
	db     *sqlx.DB
	redis  *redis.Client
	logger *zap.Logger
}

// NewRepository creates a new base repository
func NewRepository(db *sqlx.DB, redis *redis.Client, logger *zap.Logger) *Repository {
	return &Repository{
		db:     db,
		redis:  redis,
		logger: logger,
	}
}

// DB returns the database connection
func (r *Repository) DB() *sqlx.DB {
	return r.db
}

// Redis returns the redis client
func (r *Repository) Redis() *redis.Client {
	return r.redis
}

// Logger returns the logger
func (r *Repository) Logger() *zap.Logger {
	return r.logger
}

// Transaction executes a function within a database transaction
func (r *Repository) Transaction(ctx context.Context, fn func(*sqlx.Tx) error) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()

	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("tx err: %w, rb err: %v", err, rbErr)
		}
		return err
	}

	return tx.Commit()
}

// GetCache retrieves data from Redis cache
func (r *Repository) GetCache(ctx context.Context, key string) (string, error) {
	val, err := r.redis.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	return val, err
}

// SetCache stores data in Redis cache with expiration
func (r *Repository) SetCache(ctx context.Context, key string, value any, expiration time.Duration) error {
	return r.redis.Set(ctx, key, value, expiration).Err()
}

// DeleteCache removes data from Redis cache
func (r *Repository) DeleteCache(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return r.redis.Del(ctx, keys...).Err()
}

// InvalidateCachePattern deletes all keys matching a pattern
func (r *Repository) InvalidateCachePattern(ctx context.Context, pattern string) error {
	iter := r.redis.Scan(ctx, 0, pattern, 0).Iterator()
	var keys []string

	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}

	if err := iter.Err(); err != nil {
		return err
	}

	if len(keys) > 0 {
		return r.redis.Del(ctx, keys...).Err()
	}

	return nil
}

// Lock acquires a distributed lock using Redis
func (r *Repository) Lock(ctx context.Context, key string, expiration time.Duration) (bool, error) {
	return r.redis.SetNX(ctx, "lock:"+key, "1", expiration).Result()
}

// Unlock releases a distributed lock
func (r *Repository) Unlock(ctx context.Context, key string) error {
	return r.redis.Del(ctx, "lock:"+key).Err()
}

// IncrementCounter atomically increments a counter in Redis
func (r *Repository) IncrementCounter(ctx context.Context, key string, increment int64) (int64, error) {
	return r.redis.IncrBy(ctx, key, increment).Result()
}

// GetOrCreate executes getter, and if no rows, executes creator
func GetOrCreate[T any](
	ctx context.Context,
	getter func() (*T, error),
	creator func() (*T, error),
) (*T, bool, error) {
	// Try to get existing
	result, err := getter()
	if err == nil && result != nil {
		return result, false, nil
	}

	if err != nil && err != sql.ErrNoRows {
		return nil, false, err
	}

	// Create new
	result, err = creator()
	if err != nil {
		return nil, false, err
	}

	return result, true, nil
}

// Pagination helpers
type Pagination struct {
	Page     int `json:"page"`
	PerPage  int `json:"per_page"`
	Total    int `json:"total"`
	LastPage int `json:"last_page"`
}

func (p *Pagination) GetOffset() int {
	return (p.Page - 1) * p.PerPage
}

func (p *Pagination) GetLimit() int {
	return p.PerPage
}

func NewPagination(page, perPage int) *Pagination {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 10
	}
	if perPage > 100 {
		perPage = 100
	}

	return &Pagination{
		Page:    page,
		PerPage: perPage,
	}
}

func (p *Pagination) SetTotal(total int) {
	p.Total = total
	p.LastPage = (total + p.PerPage - 1) / p.PerPage
}
