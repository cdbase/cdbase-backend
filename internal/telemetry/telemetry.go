package telemetry

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
)

var (
	// Global tracer provider
	TracerProvider *sdktrace.TracerProvider
	// Global meter provider
	MeterProvider metric.MeterProvider
	// Common instruments
	ServerRequestCounter  metric.Int64Counter
	ServerRequestDuration metric.Float64Histogram
	ActiveConnections     metric.Int64UpDownCounter
)

// InitProvider initializes OpenTelemetry providers
func InitProvider(serviceName, serviceVersion string) (func(), error) {
	ctx := context.Background()

	environment := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r < 0x20 {
			return -1
		}
		return r
	}, os.Getenv("ENVIRONMENT"))
	if environment == "" {
		environment = "development"
	}

	log.Printf("Initializing OpenTelemetry in %s mode", environment) //nolint:gosec // G706: environment is sanitized above and is server config, not user input

	// Create resource
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(serviceName),
			semconv.ServiceVersion(serviceVersion),
			semconv.DeploymentEnvironment(environment),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create resource: %w", err)
	}

	// Initialize trace and meter providers
	traceProvider, err := initTraceProvider(res)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize trace provider: %w", err)
	}

	meterProvider, err := initMeterProvider(res)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize meter provider: %w", err)
	}

	// Set global providers
	otel.SetTracerProvider(traceProvider)
	otel.SetMeterProvider(meterProvider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	// Store providers globally
	TracerProvider = traceProvider
	MeterProvider = meterProvider

	// Initialize common metrics
	if err := initMetrics(meterProvider); err != nil {
		return nil, fmt.Errorf("failed to initialize metrics: %w", err)
	}

	// Return cleanup function
	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := traceProvider.Shutdown(ctx); err != nil {
			log.Printf("Error shutting down trace provider: %v", err)
		}

		if err := meterProvider.Shutdown(ctx); err != nil {
			log.Printf("Error shutting down meter provider: %v", err)
		}
	}

	return cleanup, nil
}

// initTraceProvider creates and configures the trace provider
func initTraceProvider(res *resource.Resource) (*sdktrace.TracerProvider, error) {
	// Only enable stdout exporter in development
	if os.Getenv("ENVIRONMENT") == "development" {
		traceExporter, err := stdouttrace.New(
			stdouttrace.WithPrettyPrint(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create trace exporter: %w", err)
		}

		traceProvider := sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(traceExporter),
			sdktrace.WithResource(res),
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
		)
		return traceProvider, nil
	}

	// For production, create a no-op trace provider
	traceProvider := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.NeverSample()),
	)
	return traceProvider, nil
}

// initMeterProvider creates and configures the meter provider
func initMeterProvider(res *resource.Resource) (*sdkmetric.MeterProvider, error) {
	// Only enable stdout exporter in development
	if os.Getenv("ENVIRONMENT") == "development" {
		metricExporter, err := stdoutmetric.New()
		if err != nil {
			return nil, fmt.Errorf("failed to create metric exporter: %w", err)
		}

		meterProvider := sdkmetric.NewMeterProvider(
			sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(30*time.Second))),
			sdkmetric.WithResource(res),
		)
		return meterProvider, nil
	}

	// For production, create a no-op meter provider
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
	)
	return meterProvider, nil
}

// initMetrics initializes common metrics instruments
func initMetrics(mp metric.MeterProvider) error {
	meter := mp.Meter("db-flow-backend")

	var err error
	ServerRequestCounter, err = meter.Int64Counter(
		"http.server.requests.total",
		metric.WithDescription("Total number of HTTP requests"),
	)
	if err != nil {
		return fmt.Errorf("failed to create request counter: %w", err)
	}

	ServerRequestDuration, err = meter.Float64Histogram(
		"http.server.request.duration",
		metric.WithDescription("HTTP request duration in seconds"),
		metric.WithUnit("s"),
	)
	if err != nil {
		return fmt.Errorf("failed to create request duration histogram: %w", err)
	}

	ActiveConnections, err = meter.Int64UpDownCounter(
		"http.server.active_connections",
		metric.WithDescription("Number of active connections"),
	)
	if err != nil {
		return fmt.Errorf("failed to create active connections counter: %w", err)
	}

	return nil
}

// GetTracer returns a tracer for the given component
func GetTracer(name string) trace.Tracer {
	return otel.Tracer(name)
}

// GetMeter returns a meter for the given component
func GetMeter(name string) metric.Meter {
	return otel.Meter(name)
}
