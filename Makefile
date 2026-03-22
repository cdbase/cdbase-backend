# DB Flow Backend Makefile
# Provides convenient commands for local development, testing, and deployment

.PHONY: help build run test test-unit test-integration test-all clean docker docker-build docker-up docker-down docs lint format deps

GO ?= go
export GOTOOLCHAIN ?= auto
unexport GOROOT

# Default target
help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Available targets:'
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# Development targets
deps: ## Download and install Go dependencies
	$(GO) mod download
	$(GO) mod tidy

build: ## Build the Go application
	$(GO) build -o bin/server ./cmd/server

run: ## Run the application locally
	$(GO) run ./cmd/server

run-build: ## Build and run the application
	$(MAKE) build
	exec ./bin/server

# Testing targets
test: test-unit ## Run unit tests (default)
test-unit: ## Run unit tests
	@$(GO) version
	$(GO) test -v -race -coverprofile=coverage.out ./...

test-integration: ## Run integration tests (requires Docker)
	$(GO) test -v -race -tags=integration ./integration/...

test-all: ## Run all tests (unit + integration)
	$(MAKE) test-unit
	$(MAKE) test-integration

test-coverage: test-unit ## Generate coverage report
	go tool cover -html=coverage.out -o coverage.html
	@echo 'Coverage report generated: coverage.html'

# Docker targets
docker-build: ## Build Docker image
	docker build -t dbflow-backend:latest .

docker-up: ## Start services with Docker Compose
	docker-compose up -d

docker-down: ## Stop services with Docker Compose
	docker-compose down

docker-logs: ## Show Docker Compose logs
	docker-compose logs -f

docker-clean: ## Clean Docker resources
	docker-compose down -v
	docker system prune -f

# API documentation targets
docs: ## Generate OpenAPI documentation
	swag init -g cmd/server/main.go
	@echo 'API documentation generated in docs/ directory'
	@echo 'Swagger UI: https://api.cdbase.dev/swagger/index.html'

docs-serve: ## Generate docs and start server
	$(MAKE) docs
	$(MAKE) run

# Code quality targets
lint: ## Run linter
	golangci-lint run

lint-fix: ## Run linter with auto-fix
	golangci-lint run --fix

format: ## Format Go code
	go fmt ./...
	goimports -w .

security: ## Run security scan
	gosec ./...

# Database targets
db-migrate: ## Run database migrations (requires running PostgreSQL)
	dbmate up

db-rollback: ## Rollback last migration
	dbmate rollback

db-status: ## Show migration status
	dbmate status

# Local development workflow
dev: ## Start full development environment
	@echo 'Starting development environment...'
	$(MAKE) docker-up
	@echo 'Waiting for services to be ready...'
	sleep 10
	$(MAKE) docs-serve

dev-setup: ## Initial development setup
	@echo 'Setting up development environment...'
	$(MAKE) deps
	cp .env.example .env
	@echo 'Please edit .env file with your configuration'
	@echo 'Run: make dev to start the full environment'

# Cleanup targets
clean: ## Clean build artifacts
	rm -rf bin/
	rm -f coverage.out coverage.html
	rm -rf docs/

clean-all: clean ## Clean everything including Docker
	$(MAKE) docker-clean
	$(MAKE) clean

# CI/CD testing (for local testing with act)
ci-test: ## Test CI/CD pipeline locally with act
	@echo 'Testing CI/CD pipeline with act...'
	act -j test --bind

ci-build: ## Test build job with act
	act -j build --bind

ci-lint: ## Test lint job with act
	act -j lint --bind

# Environment-specific targets
env-dev: ## Deploy to development environment
	helm upgrade --install cdbase-dev ./helm/cdbase-backend \
		--namespace cdbase-dev --create-namespace \
		--values ./helm/cdbase-backend/values-dev.yaml

env-staging: ## Deploy to staging environment
	helm upgrade --install cdbase-staging ./helm/cdbase-backend \
		--namespace cdbase-staging --create-namespace \
		--values ./helm/cdbase-backend/values-staging.yaml

env-prod: ## Deploy to production environment
	helm upgrade --install cdbase-prod ./helm/cdbase-backend \
		--namespace cdbase-prod --create-namespace \
		--values ./helm/cdbase-backend/values-prod.yaml

# Quick commands
quick-test: ## Quick test run (unit only)
	$(GO) test ./... -short

quick-build: ## Quick build without optimizations
	$(GO) build -o bin/server ./cmd/server

status: ## Show status of all services
	@echo '=== Docker Compose Status ==='
	docker-compose ps
	@echo ''
	@echo '=== Kubernetes Pods (if any) ==='
	kubectl get pods --all-namespaces 2>/dev/null || echo 'kubectl not configured'

# Utility targets
install-tools: ## Install development tools
	go install github.com/swaggo/swag/cmd/swag@latest
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go install golang.org/x/tools/cmd/goimports@latest
	go install github.com/nektos/act@latest

verify: ## Run all verification checks
	$(MAKE) lint
	$(MAKE) test-all
	@echo 'All verification checks passed!'

deploy: ## Build, push, and deploy to Kubernetes
	@echo "Checking current version..."
	@current_tag=$$(grep 'tag: "' helm/cdbase-backend/values.yaml | awk -F '"' '{print $$2}'); \
	echo "Current version: $$current_tag"; \
	IFS='.' read -r major minor patch <<< "$$current_tag"; \
	new_patch=$$((patch + 1)); \
	new_tag="$$major.$$minor.$$new_patch"; \
	echo "New version: $$new_tag"; \
	sed -i '' "s/tag: \"$$current_tag\"/tag: \"$$new_tag\"/" helm/cdbase-backend/values.yaml; \
	echo "Updated values.yaml to version $$new_tag"; \
	echo "Building and pushing Docker image..."; \
	docker buildx build --platform linux/amd64 -t ghcr.io/cdbase/cdbase-backend:$$new_tag --push .; \
	echo "Deploying to Kubernetes..."; \
	helm upgrade --install -n cdbase cdbase helm/cdbase-backend/; \
	echo "Deployment completed successfully!"
