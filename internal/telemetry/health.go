package telemetry

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// HealthChecker provides health check functionality
type HealthChecker struct {
	db          *pgxpool.Pool
	isReady     int32 // atomic flag for readiness
	startupTime time.Time
	tracer      trace.Tracer
}

// NewHealthChecker creates a new health checker
func NewHealthChecker(db *pgxpool.Pool) *HealthChecker {
	return &HealthChecker{
		db:          db,
		startupTime: time.Now(),
		tracer:      GetTracer("health-checker"),
	}
}

// SetReady marks the service as ready
func (h *HealthChecker) SetReady() {
	atomic.StoreInt32(&h.isReady, 1)
}

// SetNotReady marks the service as not ready
func (h *HealthChecker) SetNotReady() {
	atomic.StoreInt32(&h.isReady, 0)
}

// IsReady returns true if the service is ready
func (h *HealthChecker) IsReady() bool {
	return atomic.LoadInt32(&h.isReady) == 1
}

// HealthStatus represents the health check response
type HealthStatus struct {
	Status    string            `json:"status"`
	Timestamp time.Time         `json:"timestamp"`
	Uptime    string            `json:"uptime"`
	Checks    map[string]string `json:"checks,omitempty"`
}

// LivenessHandler handles liveness probes
// This should always return 200 if the process is running
func (h *HealthChecker) LivenessHandler(c *gin.Context) {
	_, span := h.tracer.Start(c.Request.Context(), "health.liveness")
	defer span.End()

	span.SetAttributes(
		attribute.String("health.check.type", "liveness"),
	)

	c.JSON(http.StatusOK, HealthStatus{
		Status:    "healthy",
		Timestamp: time.Now(),
		Uptime:    time.Since(h.startupTime).String(),
	})
}

// ReadinessHandler handles readiness probes
// This checks if the service is ready to accept traffic
func (h *HealthChecker) ReadinessHandler(c *gin.Context) {
	ctx, span := h.tracer.Start(c.Request.Context(), "health.readiness")
	defer span.End()

	span.SetAttributes(
		attribute.String("health.check.type", "readiness"),
	)

	if !h.IsReady() {
		span.SetAttributes(attribute.Bool("health.ready", false))
		c.JSON(http.StatusServiceUnavailable, HealthStatus{
			Status:    "not ready",
			Timestamp: time.Now(),
			Uptime:    time.Since(h.startupTime).String(),
		})
		return
	}

	// Check database connectivity
	checks := make(map[string]string)
	dbStatus := "ok"

	if h.db != nil {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		if err := h.db.Ping(ctx); err != nil {
			dbStatus = "failed: " + err.Error()
			span.SetAttributes(
				attribute.Bool("health.ready", false),
				attribute.String("health.db.status", dbStatus),
			)
			c.JSON(http.StatusServiceUnavailable, HealthStatus{
				Status:    "not ready",
				Timestamp: time.Now(),
				Uptime:    time.Since(h.startupTime).String(),
				Checks: map[string]string{
					"database": dbStatus,
				},
			})
			return
		}
	}

	checks["database"] = dbStatus
	span.SetAttributes(
		attribute.Bool("health.ready", true),
		attribute.String("health.db.status", dbStatus),
	)

	c.JSON(http.StatusOK, HealthStatus{
		Status:    "ready",
		Timestamp: time.Now(),
		Uptime:    time.Since(h.startupTime).String(),
		Checks:    checks,
	})
}

// StartupHandler handles startup probes
// This checks if the service has completed initialization
func (h *HealthChecker) StartupHandler(c *gin.Context) {
	_, span := h.tracer.Start(c.Request.Context(), "health.startup")
	defer span.End()

	span.SetAttributes(
		attribute.String("health.check.type", "startup"),
	)

	// For now, we consider the service started when it's ready
	// In a real application, you might want to check specific initialization tasks
	if !h.IsReady() {
		span.SetAttributes(attribute.Bool("health.started", false))
		c.JSON(http.StatusServiceUnavailable, HealthStatus{
			Status:    "starting",
			Timestamp: time.Now(),
			Uptime:    time.Since(h.startupTime).String(),
		})
		return
	}

	span.SetAttributes(attribute.Bool("health.started", true))
	c.JSON(http.StatusOK, HealthStatus{
		Status:    "started",
		Timestamp: time.Now(),
		Uptime:    time.Since(h.startupTime).String(),
	})
}

// SetupHealthRoutes sets up health check routes
func (h *HealthChecker) SetupHealthRoutes(router *gin.Engine) {
	// Liveness probe - always returns 200 if process is running
	router.GET("/health", h.LivenessHandler)
	router.GET("/live", h.LivenessHandler)

	// Readiness probe - checks if service is ready to accept traffic
	router.GET("/ready", h.ReadinessHandler)

	// Startup probe - checks if service has completed initialization
	router.GET("/startup", h.StartupHandler)
}
