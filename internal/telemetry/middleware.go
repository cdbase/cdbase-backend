package telemetry

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// TelemetryMiddleware adds OpenTelemetry instrumentation to Gin
func TelemetryMiddleware() gin.HandlerFunc {
	tracer := GetTracer("gin-middleware")

	return func(c *gin.Context) {
		startTime := time.Now()

		// Start span for the request
		ctx, span := tracer.Start(c.Request.Context(), c.Request.Method+" "+c.FullPath())
		defer span.End()

		// Set common span attributes
		span.SetAttributes(
			attribute.String("http.method", c.Request.Method),
			attribute.String("http.url", c.Request.URL.String()),
			attribute.String("http.scheme", c.Request.URL.Scheme),
			attribute.String("http.host", c.Request.Host),
			attribute.String("http.user_agent", c.Request.UserAgent()),
			attribute.String("http.remote_addr", c.Request.RemoteAddr),
		)

		// Store span in context for downstream handlers
		c.Request = c.Request.WithContext(ctx)

		// Process request
		c.Next()

		// Record request metrics
		duration := time.Since(startTime).Seconds()
		statusCode := c.Writer.Status()

		// Update span with response info
		span.SetAttributes(
			attribute.Int("http.status_code", statusCode),
			attribute.Float64("http.response.duration_ms", duration*1000),
		)

		// Set span status based on HTTP status code
		if statusCode >= 400 && statusCode < 500 {
			span.SetAttributes(attribute.String("error.type", "client_error"))
		} else if statusCode >= 500 {
			span.SetAttributes(attribute.String("error.type", "server_error"))
		}

		// Record metrics
		if ServerRequestCounter != nil {
			ServerRequestCounter.Add(ctx, 1, metric.WithAttributes(
				attribute.String("method", c.Request.Method),
				attribute.String("path", c.FullPath()),
				attribute.String("status", strconv.Itoa(statusCode)),
			))
		}

		if ServerRequestDuration != nil {
			ServerRequestDuration.Record(ctx, duration, metric.WithAttributes(
				attribute.String("method", c.Request.Method),
				attribute.String("path", c.FullPath()),
				attribute.String("status", strconv.Itoa(statusCode)),
			))
		}

		// Track active connections
		if ActiveConnections != nil {
			ActiveConnections.Add(ctx, 1)
			defer ActiveConnections.Add(ctx, -1)
		}
	}
}

// ErrorHandlerMiddleware captures errors and adds them to spans
func ErrorHandlerMiddleware() gin.HandlerFunc {
	tracer := GetTracer("error-handler")

	return func(c *gin.Context) {
		c.Next()

		// Check if there were any errors during processing
		if len(c.Errors) > 0 {
			_, span := tracer.Start(c.Request.Context(), "error-handling")
			defer span.End()

			for _, err := range c.Errors {
				span.SetAttributes(
					attribute.String("error.message", err.Error()),
					attribute.String("error.type", strconv.FormatUint(uint64(err.Type), 10)),
				)
			}
		}
	}
}
