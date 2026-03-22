# Build stage
FROM golang:1.26-alpine AS builder

# Install ca-certificates for SSL connections and git for version info
RUN apk add --no-cache ca-certificates git

# Set the working directory
WORKDIR /app

# Copy go mod and sum files
COPY go.mod go.sum ./

# Download dependencies
RUN go mod download

# Copy source code
COPY . .

# Ensure migrations directory exists
RUN mkdir -p /app/migrations

# Build the application
RUN CGO_ENABLED=0 GOOS=linux go build -o main ./cmd/server

# Final stage - minimal alpine image
FROM alpine:latest

# Install ca-certificates for SSL, curl for health checks, postgresql-client for pg_isready, and wget for downloading dbmate
RUN apk --no-cache add ca-certificates curl postgresql-client wget

# Install dbmate binary
# NOTE: Keep this version aligned with go.mod: github.com/amacneil/dbmate/v2
RUN DBMATE_VERSION="v2.21.0" && \
    ARCH=$(uname -m) && \
    if [ "$ARCH" = "aarch64" ]; then \
        DBMATE_ARCH="linux-arm64"; \
    else \
        DBMATE_ARCH="linux-amd64"; \
    fi && \
    wget -O /usr/local/bin/dbmate "https://github.com/amacneil/dbmate/releases/download/${DBMATE_VERSION}/dbmate-${DBMATE_ARCH}" && \
    chmod +x /usr/local/bin/dbmate && \
    dbmate --version

# Create non-root user
RUN addgroup -g 1001 -S appgroup && \
    adduser -u 1001 -S appuser -G appgroup

# Set the working directory
WORKDIR /app

# Copy the binary from builder stage
COPY --from=builder /app/main .

# Copy migrations directory
COPY --from=builder /app/db/migrations ./migrations/

# Create temp directory with proper permissions
RUN mkdir -p /app/temp && \
    chown -R appuser:appgroup /app

# Switch to non-root user
USER appuser

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD curl -f http://localhost:8080/health || exit 1

# Expose port
EXPOSE 8080

# Run the binary
CMD ["./main"]
