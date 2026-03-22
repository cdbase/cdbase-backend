# DB Flow Backend - Complete Deployment Guide

This guide covers the complete setup and deployment of the DB Flow Backend service with testing, CI/CD, and Kubernetes deployment.

## 📋 Table of Contents

1. [Prerequisites](#prerequisites)
2. [Local Development](#local-development)
3. [Testing](#testing)
4. [OpenAPI Documentation](#openapi-documentation)
5. [CI/CD Pipeline](#cicd-pipeline)
6. [Kubernetes Deployment with Helm](#kubernetes-deployment-with-helm)
7. [Environment Configuration](#environment-configuration)
8. [Monitoring and Observability](#monitoring-and-observability)

## 🚀 Prerequisites

- Go 1.23+
- Docker & Docker Compose
- Kubernetes cluster (local: minikube, kind, or Docker Desktop)
- Helm 3.12+
- PostgreSQL client tools (optional)

## 🏠 Local Development

### 1. Clone and Setup

```bash
git clone <repository-url>
cd db-flow-backend
cp .env.example .env
# Edit .env with your local configuration
```

### 2. Start Local Stack

```bash
docker-compose up -d
```

This starts:
- PostgreSQL (port 5432)
- Go Backend (port 8080)

### 3. Run Application

```bash
go run ./cmd/server
```

### 4. Access Services

- API: http://localhost:8080
- Swagger UI: http://localhost:8080/swagger/index.html

## 🧪 Testing

### Unit Tests

```bash
# Run all unit tests
go test -v -race ./...

# Run tests with coverage
go test -v -race -coverprofile=coverage.out ./...
go tool cover -html=coverage.out -o coverage.html
```

### Integration Tests

```bash
# Run integration tests with testcontainers
go test -v -race -tags=integration ./integration/...
```

### Test Structure

```
internal/handlers/
├── migration_test.go      # Unit tests for migration handlers
├── environment_test.go    # Unit tests for environment handlers
└── migration_execution_test.go # Unit tests for execution handlers

integration/
└── dbmate_test.go         # Integration tests with real PostgreSQL
```

## 📚 OpenAPI Documentation

### Generate Documentation

```bash
# Install swag CLI
go install github.com/swaggo/swag/cmd/swag@latest

# Generate OpenAPI specs
swag init -g cmd/server/main.go
```

### Access Documentation

- Swagger JSON: http://localhost:8080/swagger/doc.json
- Swagger UI: http://localhost:8080/swagger/index.html

### API Endpoints

#### Migrations
- `GET /api/v1/migrations` - List all migrations
- `POST /api/v1/migrations` - Create migration
- `GET /api/v1/migrations/{id}` - Get migration details
- `POST /api/v1/migrations/{id}/approve/{env_id}` - Approve migration
- `POST /api/v1/migrations/{id}/reject/{env_id}` - Reject migration
- `POST /api/v1/migrations/{id}/apply/{env_id}` - Apply migration
- `POST /api/v1/migrations/{id}/rollback/{env_id}` - Rollback migration
- `GET /api/v1/migrations/status/{env_id}` - Get migration status

#### Environments
- `GET /api/v1/environments` - List environments
- `POST /api/v1/environments` - Create environment
- `GET /api/v1/environments/{id}` - Get environment details

## 🔄 CI/CD Pipeline

### GitHub Actions Workflow

The pipeline includes:
1. **Test Job**: Unit + integration tests
2. **Lint Job**: Code quality and security scanning
3. **Build Job**: Multi-platform Docker image build
4. **Deploy Jobs**: Environment-specific deployments

### Required Secrets

Set these in GitHub repository settings:

```yaml
# Development
# Kubernetes Configuration
KUBE_CONFIG: <base64-encoded kubeconfig>
```

### Pipeline Triggers

- **Pull Requests**: Tests and linting only
- **Main Branch**: Tests + build + deployment
- **Releases**: Full pipeline with deployment

## 🔄 Database Migration Strategy

### Overview

The service uses **Helm hooks** to automatically apply database migrations during deployment. This ensures database schema changes are applied reliably and consistently.

### Migration Job Features

- **Automatic Execution**: Runs before application deployment (pre-install, pre-upgrade hooks)
- **Database Readiness**: Uses `pg_isready` to ensure PostgreSQL is ready before migrations
- **Retry Logic**: Automatic retries on transient failures (backoffLimit: 3)
- **Timeout Protection**: 5-minute timeout to prevent hung migrations
- **Emergency Skip**: Can skip migrations for emergency rollbacks

### Migration Process

1. **Helm Install/Upgrade**: Migration job runs automatically
2. **Database Check**: Waits for PostgreSQL readiness
3. **Migration Execution**: Runs `dbmate migrate` with timeout
4. **Success**: Application deploys only after migrations complete
5. **Failure**: Deployment blocks until migration issues are resolved

### Emergency Procedures

**Skip Migrations (Emergency Rollback):**
```bash
helm upgrade dbflow ./helm/dbflow-backend \
  --set migration.skip=true \
  --namespace dbflow-infra
```

**Check Migration Job Status:**
```bash
kubectl get jobs -n dbflow-infra -l app.kubernetes.io/component=migration
kubectl logs -n dbflow-infra <migration-job-name>
```

**Manual Migration (if needed):**
```bash
kubectl exec -it deployment/dbflow-backend -n dbflow-infra -- \
  ./dbmate --url "${DATABASE_URL}" migrate
```

## ☸️ Kubernetes Deployment with Helm

### 1. Install Dependencies

```bash
helm dependency update ./helm/dbflow-backend
```

### 2. Deploy Application

```bash
helm upgrade --install dbflow ./helm/dbflow-backend \
  --namespace dbflow-infra \
  --create-namespace \
  --set database.url="postgres://user:pass@host:5432/db" \
  --set auth.jwtSecret="your-jwt-secret" \
  --set environment="production"
```

#### Optional: Enable Ingress

```bash
helm upgrade --install dbflow ./helm/dbflow-backend \
  --namespace dbflow-infra \
  --create-namespace \
  --set database.url="postgres://user:pass@host:5432/db" \
  --set auth.jwtSecret="your-jwt-secret" \
  --set environment="production" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=your-domain.com \
  --set ingress.annotations."kubernetes\.io/ingress\.class"=nginx
```

#### Optional: Enable TLS with Cert-Manager

```bash
helm upgrade --install dbflow ./helm/dbflow-backend \
  --namespace dbflow-infra \
  --create-namespace \
  --set database.url="postgres://user:pass@host:5432/db" \
  --set auth.jwtSecret="your-jwt-secret" \
  --set environment="production" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=your-domain.com \
  --set ingress.tls[0].secretName=your-domain-tls \
  --set ingress.tls[0].hosts[0]=your-domain.com \
  --set ingress.annotations."cert-manager\.io/cluster-issuer"=letsencrypt-prod
```

### 3. Verify Deployment

```bash
# Check pods
kubectl get pods -n dbflow-infra

# Check services
kubectl get svc -n dbflow-infra

# Check ingress (if enabled)
kubectl get ingress -n dbflow-infra

# Port-forward for testing
kubectl port-forward -n dbflow-infra svc/dbflow-dbflow-backend 8080:80

# Check logs
kubectl logs -n dbflow-infra deployment/dbflow-dbflow-backend -f
```

## 🔧 Environment Configuration

### Key Environment Variables

- **ENVIRONMENT**: Controls OpenTelemetry verbosity
  - `development`: Verbose telemetry output for debugging
  - `production`: Silent telemetry (no-op exporters)
- **DATABASE_URL**: PostgreSQL connection string
- **JWT_SECRET**: JWT token secret for authentication
- **SERVER_PORT**: Server port (default: 8080)
- **MIGRATION_SKIP**: Emergency flag to skip database migrations
- **MIGRATION_TIMEOUT**: Migration job timeout (default: 5m)

### Application Configuration

- **Replicas**: Configurable via Helm values (default: 1)
- **Resources**: Configurable via Helm values (default: CPU: 500m, Memory: 512Mi)
- **Autoscaling**: Optional, configured via Helm values
- **Logging**: JSON format, level configurable
- **OpenTelemetry**: Controlled by ENVIRONMENT variable
- **TLS**: Optional, configured via Helm values
- **Ingress**: Optional, configured via Helm values

### Secrets Management

```bash
# Create secrets manually
kubectl create secret generic dbflow \
  --from-literal=database-url="postgres://user:pass@host:5432/db" \
  --from-literal=jwt-secret="your-jwt-secret" \
  --namespace dbflow-infra
```

### Security Best Practices

- Use **sealed-secrets** or **external-secrets** operator for production
- Store secrets in external secret manager (Vault, AWS Secrets Manager)
- Never commit secrets to git

## 📊 Monitoring and Observability

### Health Checks

- **Liveness Probe**: `/health` endpoint
- **Readiness Probe**: `/health` endpoint
- **Startup Probe**: Optional for long startups

### Metrics (Optional)

Add Prometheus metrics by:

```yaml
# In values.yaml
metrics:
  enabled: true
  port: 9090
  path: /metrics
```

### Logging

- **Development**: Text format, debug level
- **Production**: JSON format, warn level
- **Structured logs**: Include request ID, user ID, correlation ID

### Tracing (Optional)

Add OpenTelemetry tracing:

```yaml
# In values.yaml
tracing:
  enabled: true
  endpoint: "http://jaeger:14268/api/traces"
```

## 🔒 Security Considerations

1. **Network Policies**: Restrict pod-to-pod communication
2. **Pod Security**: Run as non-root, read-only filesystem
3. **RBAC**: Use service accounts with minimal permissions
4. **Secrets**: Encrypt at rest, use external secret management
5. **TLS**: Enable for all external communication
6. **Image Security**: Use vulnerability scanning, non-root containers

## 🚨 Troubleshooting

### Migration Job Issues

**Migration Timeout:**
```bash
# Check migration job status
kubectl get jobs -n <namespace> -l app.kubernetes.io/component=migration

# View migration logs
kubectl logs -n <namespace> <migration-job-name>

# Increase timeout if needed
helm upgrade dbflow ./helm/dbflow-backend \
  --set migration.activeDeadlineSeconds=600 \
  --namespace <namespace>
```

**Database Connection Errors:**
```bash
# Check database readiness
kubectl exec -it deployment/dbflow-backend -n <namespace> -- \
  pg_isready -h <db-host> -p 5432

# Test connection manually
kubectl exec -it deployment/dbflow-backend -n <namespace> -- \
  ./dbmate --url "${DATABASE_URL}" status
```

**Migration Conflicts:**
```bash
# Check current migration status
kubectl exec -it deployment/dbflow-backend -n <namespace> -- \
  ./dbmate --url "${DATABASE_URL}" status

# Force rollback (emergency only)
kubectl exec -it deployment/dbflow-backend -n <namespace> -- \
  ./dbmate --url "${DATABASE_URL}" rollback
```

### Common Issues

1. **Pods not starting**: Check resource limits, image pull secrets
2. **Database connection failed**: Verify secrets, network policies
3. **Migration failures**: Check logs, database permissions
4. **OpenTelemetry verbosity**: Set ENVIRONMENT=production for silent mode

### Debug Commands

```bash
# Check pod status
kubectl describe pod -n <namespace> <pod-name>

# Check logs
kubectl logs -n <namespace> <pod-name> -f

# Port-forward for debugging
kubectl port-forward -n <namespace> svc/<service-name> 8080:80

# Check migration job specifically
kubectl get jobs -n <namespace> -l app.kubernetes.io/component=migration
kubectl logs -n <namespace> job/<migration-job-name>
```

## 📋 Version Compatibility

### Critical Alignment

- **dbmate**: v2.21.0 (Dockerfile and go.mod must match)
- **Go**: 1.23+ (required for current build)
- **PostgreSQL**: 12+ (for migration compatibility)

### Version Update Procedure

When updating dbmate version:

1. Update Dockerfile: `DBMATE_VERSION="vX.Y.Z"`
2. Update go.mod: `go get github.com/amacneil/dbmate/v2@vX.Y.Z`
3. Update comment in Dockerfile to maintain alignment
4. Test migrations with new version

### Rollback Procedures

**Helm Rollback:**
```bash
# List releases
helm history dbflow -n <namespace>

# Rollback to previous version
helm rollback dbflow <revision> -n <namespace>

# Emergency rollback with migration skip
helm rollback dbflow <revision> -n <namespace> \
  --set migration.skip=true
```

# Exec into pod
kubectl exec -n <namespace> <pod-name> -- /bin/sh

# Check events
kubectl get events -n <namespace> --sort-by='.lastTimestamp'
```

## 📈 Scaling and Performance

### Horizontal Scaling

- **HPA**: Automatic scaling based on CPU/memory
- **Pod Anti-Affinity**: Spread pods across nodes
- **Database Scaling**: Use read replicas, connection pooling

### Performance Tuning

- **Database**: Optimize queries, add indexes
- **Application**: Connection pooling, caching
- **Network**: Enable compression, optimize timeouts

## 🔄 Migration Strategy

### Database Migrations

1. **Never auto-migrate in Helm hooks** (too risky)
2. **Use manual migration jobs** or separate pipeline
3. **Backup before migrations**
4. **Test migrations in staging first**

### Application Updates

1. **Rolling updates** with zero downtime
2. **Canary deployments** for critical changes
3. **Rollback strategy** with quick revert capability

## 📝 Maintenance

### Regular Tasks

1. **Update dependencies**: Monthly security updates
2. **Rotate secrets**: Quarterly or as needed
3. **Backup databases**: Daily automated backups
4. **Monitor logs**: Set up alerting for errors
5. **Review resources**: Adjust based on usage patterns

### Disaster Recovery

1. **Database backups**: Point-in-time recovery
2. **Configuration backups**: Git version control
3. **Infrastructure as Code**: Terraform/CloudFormation
4. **Documentation**: Keep procedures up to date

## 🎯 Next Steps

1. **Add monitoring**: Prometheus + Grafana
2. **Implement tracing**: Jaeger or Zipkin
3. **Add alerting**: PagerDuty or Slack
4. **Performance testing**: Load testing with k6
5. **Security audit**: Regular security assessments

## 📞 Support

For issues and questions:
1. Check this documentation
2. Review GitHub Issues
3. Check application logs
4. Contact the development team

---

This comprehensive setup provides a production-ready database change management service with proper testing, CI/CD, and deployment automation.
