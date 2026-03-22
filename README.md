# CdBase Backend

Backend service for [CdBase](https://cdbase.dev) — a database change management platform with automated migration support via Helm hooks.

🌐 **Website:** [cdbase.dev](https://cdbase.dev)

## Features

- RESTful API for migration management
- PostgreSQL integration with pgx
- JWT authentication middleware
- Google SSO authentication
- Environment and database management
- Migration approval workflow (create → approve → apply)
- SQL validation with builtin rules
- Automated database migrations with dbmate
- OpenTelemetry observability (environment-controlled)
- Slack notifications for migration events
- Helm-based deployment with migration hooks
- Swagger API documentation

## Architecture

```
Client → Go Backend → PostgreSQL
         (with automated migrations via Helm hooks)
```

The service uses a simplified architecture with PostgreSQL as the only dependency. Database migrations are automatically applied during Helm deployment using pre-install and pre-upgrade hooks.

## Setup

1. Copy environment variables:
```bash
cp .env.example .env
```

2. Install dependencies:
```bash
make deps
```

3. Run the server:
```bash
make run
```

## Makefile

Run `make help` to see all available targets. Key commands:

### Development

| Command | Description |
|---------|-------------|
| `make deps` | Download and install Go dependencies |
| `make build` | Build the Go application to `bin/server` |
| `make run` | Run the application locally |
| `make run-build` | Build and run the application |
| `make dev` | Start full development environment (Docker + server) |
| `make dev-setup` | Initial development setup (deps + .env) |

### Testing

| Command | Description |
|---------|-------------|
| `make test` | Run unit tests (default) |
| `make test-unit` | Run unit tests with race detection and coverage |
| `make test-integration` | Run integration tests (requires Docker) |
| `make test-all` | Run all tests (unit + integration) |
| `make test-coverage` | Generate HTML coverage report |
| `make quick-test` | Quick test run (unit only, short mode) |

### Code Quality

| Command | Description |
|---------|-------------|
| `make lint` | Run golangci-lint |
| `make lint-fix` | Run linter with auto-fix |
| `make format` | Format Go code (gofmt + goimports) |
| `make security` | Run security scan (gosec) |
| `make verify` | Run all checks (lint + test-all) |

### Docker

| Command | Description |
|---------|-------------|
| `make docker-build` | Build Docker image |
| `make docker-up` | Start services with Docker Compose |
| `make docker-down` | Stop services |
| `make docker-logs` | Show Docker Compose logs |
| `make docker-clean` | Clean Docker resources |

### Database

| Command | Description |
|---------|-------------|
| `make db-migrate` | Run database migrations (dbmate up) |
| `make db-rollback` | Rollback last migration |
| `make db-status` | Show migration status |

### Deployment

| Command | Description |
|---------|-------------|
| `make deploy` | Build, push Docker image, and deploy to Kubernetes (auto-increments patch version) |
| `make env-dev` | Deploy to development environment |
| `make env-staging` | Deploy to staging environment |
| `make env-prod` | Deploy to production environment |

### Other

| Command | Description |
|---------|-------------|
| `make docs` | Generate OpenAPI/Swagger documentation |
| `make install-tools` | Install development tools (swag, golangci-lint, goimports, act) |
| `make status` | Show status of Docker Compose and Kubernetes pods |
| `make ci-test` | Test CI/CD pipeline locally with act |

## API Endpoints

All protected endpoints require JWT token in the `Authorization: Bearer <token>` header.

### System (public)

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/system/setup` | Get setup status |
| `POST` | `/api/v1/system/setup` | Initial system setup |

### Auth (public)

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/api/v1/auth/login` | Login with email/password |
| `GET` | `/api/v1/auth/google` | Initiate Google SSO |
| `GET` | `/api/v1/auth/google/callback` | Google SSO callback |
| `GET` | `/api/v1/sso/status` | Get SSO configuration status |

### Auth (protected)

| Method | Path | Description |
|--------|------|-------------|
| `PUT` | `/api/v1/auth/update-password` | Update current user password |

### Migrations

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/api/v1/migrations` | user | List all migrations |
| `POST` | `/api/v1/migrations` | user | Create new migration |
| `POST` | `/api/v1/migrations/validate` | user | Validate migration SQL against rules |
| `GET` | `/api/v1/migrations/:id` | user | Get migration with deployments |
| `PUT` | `/api/v1/migrations/:id` | user | Update migration (resets failed/rejected deployments to pending) |
| `DELETE` | `/api/v1/migrations/:id` | admin | Delete migration |
| `POST` | `/api/v1/migrations/:id/deploy` | user | Create deployment for environment |
| `POST` | `/api/v1/migrations/:id/approve/:env_id` | admin/moderator | Approve migration for environment |
| `POST` | `/api/v1/migrations/:id/reject/:env_id` | user | Reject migration for environment |
| `POST` | `/api/v1/migrations/:id/apply/:env_id` | user | Apply migration to environment database |
| `POST` | `/api/v1/migrations/:id/rollback/:env_id/:db_id` | user | Rollback migration |
| `GET` | `/api/v1/migrations/status/:env_id` | user | Get migration status for environment |

### Environments & Databases

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/api/v1/environments` | user | List all environments |
| `POST` | `/api/v1/environments` | user | Create new environment |
| `GET` | `/api/v1/environments/:id` | user | Get specific environment |
| `GET` | `/api/v1/environments/:id/databases` | user | List databases for environment |
| `POST` | `/api/v1/environments/:id/databases` | admin | Create database |
| `GET` | `/api/v1/environments/:id/databases/:db_id` | user | Get specific database |
| `PUT` | `/api/v1/environments/:id/databases/:db_id` | admin/moderator | Update database |
| `DELETE` | `/api/v1/environments/:id/databases/:db_id` | admin/moderator | Delete database |
| `POST` | `/api/v1/environments/:id/databases/:db_id/test` | admin/moderator | Test database connection |
| `POST` | `/api/v1/environments/:id/databases/test` | admin | Test connection before creating |

### Admin

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/admin/users` | List all users |
| `POST` | `/api/v1/admin/users` | Create user |
| `PUT` | `/api/v1/admin/users/:id` | Update user |
| `PUT` | `/api/v1/admin/users/:id/roles` | Update user roles |
| `DELETE` | `/api/v1/admin/users/:id` | Delete user |
| `POST` | `/api/v1/admin/promote/:email` | Promote user to admin |
| `POST` | `/api/v1/admin/first/:email` | Create first admin |
| `GET` | `/api/v1/admin/sso/settings` | Get SSO settings |
| `PUT` | `/api/v1/admin/sso/settings/:provider` | Update SSO settings |
| `GET` | `/api/v1/admin/slack/settings` | Get Slack settings |
| `PUT` | `/api/v1/admin/slack/settings` | Update Slack settings |

### SQL Validation (admin)

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/admin/sql-validation/catalog` | Get builtin SQL review rule catalog |
| `GET` | `/api/v1/admin/sql-validation/rules` | Get configured SQL validation rules |
| `PUT` | `/api/v1/admin/sql-validation/groups/:id` | Update validation rule group |
| `PUT` | `/api/v1/admin/sql-validation/rules/:id` | Update validation rule |

### Statistics (admin/moderator)

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/stats/migrations/creation` | Migration creation stats |
| `GET` | `/api/v1/stats/migrations/creation/series` | Migration creation time series |
| `GET` | `/api/v1/stats/migrations/events` | Migration events stats |

### Activities (admin)

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/activities` | List activity log |

### Health & Docs

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/health` | Health check |
| `GET` | `/ready` | Readiness check |
| `GET` | `/swagger/*` | Swagger API documentation |

## Project Structure

```
cdbase-backend/
├── cmd/server/          # Main application entry point
├── internal/
│   ├── config/          # Configuration management
│   ├── database/        # Database layer and queries
│   ├── handlers/        # HTTP handlers and SQL review engine
│   ├── middleware/       # Authentication, CORS, role-based access
│   ├── services/        # Business logic (dbmate, encryption, slack)
│   ├── telemetry/       # OpenTelemetry observability
│   └── models/          # Data models matching PostgreSQL schemas
├── migrations/          # Database migration files (dbmate)
├── integration/         # Integration tests with testcontainers
├── helm/
│   └── dbflow-backend/  # Helm charts for Kubernetes deployment
├── Makefile             # Build, test, deploy commands
├── Dockerfile           # Multi-stage Docker build
└── .env.example         # Environment variables template
```

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `ENVIRONMENT` | `development` for verbose logs, `production` for silent | `development` |
| `DATABASE_URL` | PostgreSQL connection string | — |
| `JWT_SECRET` | JWT token signing secret | — |
| `SERVER_PORT` | Server port | `8080` |

## Security Notes

- Database passwords are encrypted and never logged
- OpenTelemetry verbosity is controlled by `ENVIRONMENT` variable
- Migration jobs run with proper retry logic and timeout protection
- Role-based access control: `admin`, `moderator`, `user`
