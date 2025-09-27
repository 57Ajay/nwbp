package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
)

type DB struct {
	SQL   *sqlx.DB
	Redis *redis.Client
}

// NewPostgresConnection creates a new PostgreSQL connection
func NewPostgresConnection(dsn string) (*sqlx.DB, error) {
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to postgres: %w", err)
	}

	// Set connection pool settings
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	// verify connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping postgres: %w", err)
	}

	fmt.Println("Successfully connected to PostgreSQL")
	return db, nil
}

// NewRedisConnection creates a new Redis connection
func NewRedisConnection(addr, password string, db int) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,

		// Connection pool settings
		PoolSize:     10,
		MinIdleConns: 3,
		MaxRetries:   3,
		DialTimeout:  5 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	})

	// Test the connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	fmt.Println("Successfully connected to Redis")
	return client, nil
}

// NewDatabase creates both PostgreSQL and Redis connections
func NewDatabase(postgresDS string, redisAddr string, redisPassword string, redisDB int) (*DB, error) {
	sqlDB, err := NewPostgresConnection(postgresDS)
	if err != nil {
		return nil, err
	}

	redisClient, err := NewRedisConnection(redisAddr, redisPassword, redisDB)
	if err != nil {
		// Close postgres connection if redis fails
		sqlDB.Close()
		return nil, err
	}

	return &DB{
		SQL:   sqlDB,
		Redis: redisClient,
	}, nil
}

// Close closes all database connections
func (db *DB) Close() error {
	if err := db.SQL.Close(); err != nil {
		return fmt.Errorf("failed to close postgres connection: %w", err)
	}

	if err := db.Redis.Close(); err != nil {
		return fmt.Errorf("failed to close redis connection: %w", err)
	}

	return nil
}
