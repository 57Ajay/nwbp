# A Production-Grade Backend

A high-performance, scalable news/blog platform backend built with Go, designed to handle millions of concurrent users.

## 🚀 Features

### Core Functionality
- **User Management**: Registration, authentication, role-based access control
- **Content Management**: Create, update, delete, and publish posts
- **Engagement**: Like system with race condition prevention
- **Analytics**: View tracking, trending algorithm, detailed statistics
- **Search & Filter**: Full-text search, category filtering, author filtering

### Technical Features
- **JWT Authentication** with refresh tokens
- **Rate Limiting** (global, per-user, per-endpoint)
- **Redis Caching** with automatic invalidation
- **Distributed Locking** for race condition prevention
- **Connection Pooling** for PostgreSQL
- **Graceful Shutdown**
- **Health Checks**
- **Structured Logging** with Zap
- **Request Tracing**
- **CORS Support**

### Performance Optimizations
- Denormalized counters for fast aggregations
- Batch loading of related data
- Asynchronous operations
- Optimized database indexes including GIN for full-text search
- Session-based view deduplication
- Atomic counter updates with PostgreSQL functions

## 📋 Prerequisites

- Go 1.21+
- PostgreSQL 15+
- Redis 7+
- Docker & Docker Compose (for local development)

## 🛠️ Installation

1. **Clone the repository**
```bash
git clone https://github.com/57ajay/nwbp.git
cd nwbp
```

2. **Install dependencies**
```bash
go mod download
go mod tidy
```

3. **Set up environment variables**
```bash
cp .env.example .env
# Edit .env with your configuration
```

4. **Start Docker services**
```bash
make docker-up
# or
docker-compose up -d
```

5. **Run database migrations**
```bash
# Install migrate tool
go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest

# Run migrations
make migrate-up
# or
migrate -path migrations -database "postgresql://ajay:57ajay@localhost:5432/newsdb?sslmode=disable" up
```

6. **Run the server**
```bash
make run
# or
go run cmd/server/main.go
```

The server will start on `http://localhost:8080`

## 🔑 API Endpoints

### Authentication
- `POST /api/v1/auth/register` - Register new user
- `POST /api/v1/auth/login` - User login
- `POST /api/v1/auth/refresh` - Refresh access token
- `POST /api/v1/auth/logout` - Logout (requires auth)
- `POST /api/v1/auth/change-password` - Change password (requires auth)
- `POST /api/v1/auth/forgot-password` - Request password reset
- `POST /api/v1/auth/reset-password` - Complete password reset
- `GET /api/v1/auth/verify-email?token={token}` - Verify email

### Posts
- `GET /api/v1/posts` - List posts with filters
- `GET /api/v1/posts/trending` - Get trending posts
- `GET /api/v1/posts/slug/{slug}` - Get post by slug
- `GET /api/v1/posts/{id}` - Get post by ID
- `GET /api/v1/posts/{id}/stats` - Get post statistics (author/admin only)
- `POST /api/v1/posts` - Create post (requires auth + author role)
- `PUT /api/v1/posts/{id}` - Update post (requires auth)
- `DELETE /api/v1/posts/{id}` - Delete post (requires auth)
- `POST /api/v1/posts/{id}/like` - Toggle like (requires auth)
- `POST /api/v1/posts/{id}/view` - Record view

### Health Check
- `GET /health` - Service health status

## 🔒 Authentication

The API uses JWT tokens for authentication. Include the token in the Authorization header:
```
Authorization: Bearer <your-jwt-token>
```

### User Roles
- **Reader**: Can read posts and like them (default)
- **Author**: Can create and manage their own posts
- **Editor**: Can manage all posts
- **Admin**: Full system access

## 📊 Rate Limiting

Default rate limits:
- Global: 100 requests per minute per IP
- Authentication endpoints: 10 requests per minute
- Like operations: 30 requests per minute per user

Rate limit headers are included in responses:
- `X-RateLimit-Limit`: Maximum requests allowed
- `X-RateLimit-Remaining`: Requests remaining
- `X-RateLimit-Reset`: Unix timestamp when limit resets

## 🗄️ Database Schema

### Users Table
- UUID primary keys
- Bcrypt password hashing
- Email verification
- Password reset tokens
- Role-based permissions

### Posts Table
- UUID primary keys
- Denormalized counters (views, likes, comments)
- Full-text search indexes
- SEO metadata
- Publishing workflow (draft, published, archived)

### Interactions
- Post likes with unique constraints
- Post views with session tracking
- Comments with threading support

## 🚀 Production Deployment

### Environment Variables

```env
# Server
SERVER_PORT=8080
GRPC_PORT=50051
ENV=production

# Database
DB_HOST=your-db-host
DB_PORT=5432
DB_USER=your-db-user
DB_PASSWORD=your-db-password
DB_NAME=your-db-name
DB_SSL_MODE=require

# Redis
REDIS_HOST=your-redis-host
REDIS_PORT=6379
REDIS_PASSWORD=your-redis-password

# JWT
JWT_SECRET=your-super-secret-jwt-key
JWT_EXPIRY=24h

# Firebase (for image storage)
FIREBASE_PROJECT_ID=your-project-id
FIREBASE_STORAGE_BUCKET=your-bucket
FIREBASE_CREDENTIALS_PATH=./firebase-credentials.json
```

### Docker Production Build

```dockerfile
# Dockerfile
FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o server cmd/server/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/server .
COPY --from=builder /app/.env .
CMD ["./server"]
```

### Scaling Considerations

1. **Database**: Use read replicas for scaling reads
2. **Redis**: Use Redis Cluster for high availability
3. **Load Balancing**: Deploy multiple instances behind a load balancer
4. **CDN**: Serve static content and images via CDN
5. **Monitoring**: Implement Prometheus metrics and Grafana dashboards

## 📈 Performance Benchmarks

The system is designed to handle:
- 10,000+ concurrent connections
- 1M+ daily active users
- 100M+ monthly page views
- Sub-100ms response times for cached content
- Zero-downtime deployments

## 🧪 Testing

```bash
# Run all tests
make test

# Run tests with coverage
make test-coverage

# Run benchmarks
go test -bench=. ./...
```

## 📝 TODO

- [ ] Implement email service (SendGrid/AWS SES)
- [ ] Add Firebase storage for images
- [ ] Implement comments system
- [ ] Add categories management
- [ ] Create admin dashboard API
- [ ] Implement gRPC server
- [ ] Add WebSocket support for real-time updates
- [ ] Implement full-text search with Elasticsearch
- [ ] Add metrics with Prometheus
- [ ] Create OpenAPI/Swagger documentation

## 🤝 Contributing

1. Fork the repository
2. Create your feature branch (`git checkout -b feature/AmazingFeature`)
3. Commit your changes (`git commit -m 'Add some AmazingFeature'`)
4. Push to the branch (`git push origin feature/AmazingFeature`)
5. Open a Pull Request

## 📄 License

This project is licensed under the MIT License.

## 🙏 Acknowledgments

Built with:
- [Chi Router](https://github.com/go-chi/chi) - HTTP routing
- [sqlx](https://github.com/jmoiron/sqlx) - SQL extensions
- [go-redis](https://github.com/redis/go-redis) - Redis client
- [jwt-go](https://github.com/golang-jwt/jwt) - JWT implementation
- [Zap](https://github.com/uber-go/zap) - Structured logging
