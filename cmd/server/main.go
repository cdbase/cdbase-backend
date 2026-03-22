package main

import (
	"context"
	_ "db-flow-backend/docs" // Import generated docs
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"db-flow-backend/internal/bootstrap"
	"db-flow-backend/internal/config"
	"db-flow-backend/internal/database"
	"db-flow-backend/internal/handlers"
	"db-flow-backend/internal/licensing"
	"db-flow-backend/internal/middleware"
	"db-flow-backend/internal/services"
	"db-flow-backend/internal/telemetry"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// @title CdBase Backend API
// @version 1.0
// @description Database Change Management Service API
// @termsOfService http://swagger.io/terms/

// @contact.name API Support
// @contact.url http://www.swagger.io/support
// @contact.email support@swagger.io

// @license.name MIT
// @license.url https://opensource.org/licenses/MIT

// @host api.cdbase.dev
// @BasePath /api/v1

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type "Bearer" followed by a space and JWT token.

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found")
	}

	cfg := config.Load()

	// Initialize OpenTelemetry
	serviceName := "db-flow-backend"
	serviceVersion := "1.0.0"

	cleanup, err := telemetry.InitProvider(serviceName, serviceVersion)
	if err != nil {
		log.Fatal("Failed to initialize OpenTelemetry:", err)
	}
	defer cleanup()

	log.Println("OpenTelemetry initialized successfully")

	db, err := database.NewDatabase(cfg)
	if err != nil {
		log.Println("Failed to connect to database:", err)
		cleanup()
		//nolint:gocritic // Fatal startup error, immediate exit is appropriate
		os.Exit(1)
	}
	defer db.Close()

	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()

	// Add telemetry middleware
	r.Use(telemetry.TelemetryMiddleware())
	r.Use(telemetry.ErrorHandlerMiddleware())

	r.Use(middleware.CORSMiddleware())

	// Initialize health checker
	healthChecker := telemetry.NewHealthChecker(db.Pool)
	healthChecker.SetupHealthRoutes(r)

	// Mark service as ready after basic setup is complete
	healthChecker.SetReady()

	// Initialize license service
	licenseMode := cfg.LicenseMode
	if cfg.Environment == "production" {
		licenseMode = "prod"
	}
	licenseService, err := licensing.NewLicenseService(db.Pool, licenseMode)
	if err != nil {
		log.Printf("Warning: Failed to initialize license service: %v. Defaulting to free plan.", err)
	}

	// Generate or load encryption key for database passwords
	// In production, this should come from environment variables or a secure key management system
	encryptionKey := []byte("32-byte-long-encryption-key-1234") // Exactly 32 bytes

	if err := bootstrap.EnsureFirstAdmin(context.Background(), db.Pool, bootstrap.AdminConfig{
		Email:    cfg.AdminEmail,
		Username: cfg.AdminUsername,
		Password: cfg.AdminPassword,
		FullName: cfg.AdminFullName,
	}); err != nil {
		log.Printf("Warning: failed to bootstrap first admin: %v", err)
	}

	testPort, err := bootstrap.ParseTestDBPort(cfg.TestDBPort)
	if err != nil {
		log.Printf("Warning: invalid TEST_DB_PORT: %v", err)
	} else {
		if err := bootstrap.EnsureTestDatabaseRegistered(context.Background(), db.Pool, encryptionKey, bootstrap.TestDBConfig{
			Enabled:         cfg.AutoRegisterTestDB,
			EnvironmentName: cfg.TestDBEnvironment,
			Name:            cfg.TestDBName,
			Host:            cfg.TestDBHost,
			Port:            testPort,
			Database:        cfg.TestDBDatabase,
			Username:        cfg.TestDBUsername,
			Password:        cfg.TestDBPassword,
		}); err != nil {
			log.Printf("Warning: failed to auto-register test DB: %v", err)
		}
	}

	// Initialize handlers
	activityHandler := handlers.NewActivityHandler(db)
	authHandler := handlers.NewAuthHandler(db.Pool, cfg.JWTSecret, activityHandler)
	adminHandler := handlers.NewAdminHandler(db.Pool, licenseService)
	ssoHandler := handlers.NewSSOHandler(db.Pool, cfg.JWTSecret, cfg, activityHandler)
	statsHandler := handlers.NewStatsHandler(db.Pool)
	setupHandler := handlers.NewSetupHandler(db.Pool, []byte(cfg.JWTSecret))
	databaseHandler := handlers.NewDatabaseHandler(db, encryptionKey, licenseService)
	environmentHandler := handlers.NewEnvironmentHandler(db, licenseService)
	sqlValidationHandler := handlers.NewSQLValidationHandler(db)

	dbmateService := services.NewDbmateService(cfg)
	slackService := services.NewSlackService(cfg.FrontendURL)
	migrationHandler := handlers.NewMigrationHandler(db, activityHandler, slackService)
	migrationExecutionHandler := handlers.NewMigrationExecutionHandler(db, dbmateService, encryptionKey, activityHandler, slackService)
	slackSettingsHandler := handlers.NewSlackSettingsHandler(db)
	licenseHandler := handlers.NewLicenseHandler(db.Pool, licenseService)

	// Public setup routes (no JWT required - only when system has no users)
	r.GET("/api/v1/system/setup", setupHandler.GetSetupStatus)
	r.POST("/api/v1/system/setup", setupHandler.SetupSystem)

	// Public auth routes (no JWT required)
	auth := r.Group("/api/v1/auth")
	{
		auth.POST("/login", authHandler.Login)

		// SSO authentication endpoints
		auth.GET("/google", ssoHandler.GoogleAuth)
		auth.GET("/google/callback", ssoHandler.GoogleCallback)
	}

	// Public SSO status endpoint (no auth required)
	r.GET("/api/v1/sso/status", ssoHandler.GetSSOStatus)

	// Protected routes (JWT required)
	r.Use(middleware.JWTAuth(cfg.JWTSecret, db.Pool))
	api := r.Group("/api/v1")

	// License status endpoints (available to all authenticated users)
	api.GET("/license/status", licenseHandler.GetLicenseStatus)
	api.GET("/license/features", licenseHandler.GetFeatures)

	migrations := api.Group("/migrations")
	{
		migrations.GET("", migrationHandler.GetMigrations)
		migrations.POST("", migrationHandler.CreateMigration)
		migrations.POST("/validate", migrationHandler.ValidateMigrationSQL)
		migrations.GET("/:id", migrationHandler.GetMigration)
		migrations.PUT("/:id", migrationHandler.UpdateMigration)
		migrations.DELETE("/:id", middleware.AdminOnly(), migrationHandler.DeleteMigration)
		migrations.POST("/:id/deploy", migrationHandler.CreateMigrationDeployment)
		migrations.POST("/:id/approve/:env_id", middleware.AdminOrModeratorOnly(), migrationHandler.ApproveMigration)
		migrations.POST("/:id/reject/:env_id", migrationHandler.RejectMigration)
		migrations.POST("/:id/apply/:env_id", migrationExecutionHandler.ApplyMigration)
		migrations.POST("/:id/rollback/:env_id/:db_id", middleware.RequireFeature(licenseService, licensing.FeatureMigrationRollback), migrationExecutionHandler.RollbackMigration)
		migrations.GET("/status/:env_id", migrationExecutionHandler.GetMigrationStatus)
	}

	activities := api.Group("/activities")
	activities.Use(middleware.AdminOnly())
	activities.Use(middleware.RequireFeature(licenseService, licensing.FeatureActivityLog))
	{
		activities.GET("", activityHandler.GetActivities)
	}

	stats := api.Group("/stats")
	stats.Use(middleware.AdminOrModeratorOnly())
	stats.Use(middleware.RequireFeature(licenseService, licensing.FeatureStatistics))
	{
		stats.GET("/migrations/creation", statsHandler.GetMigrationCreationStats)
		stats.GET("/migrations/creation/series", statsHandler.GetMigrationCreationSeriesStats)
		stats.GET("/migrations/events", statsHandler.GetMigrationEventsStats)
	}

	environments := api.Group("/environments")
	{
		environments.GET("", environmentHandler.GetEnvironments)
		environments.POST("", environmentHandler.CreateEnvironment)
		environments.GET("/:id", environmentHandler.GetEnvironment)

		// Database CRUD routes
		environments.GET("/:id/databases", databaseHandler.GetDatabases)
		environments.POST("/:id/databases", middleware.AdminOnly(), databaseHandler.CreateDatabase)
		environments.GET("/:id/databases/:db_id", databaseHandler.GetDatabase)
		environments.PUT("/:id/databases/:db_id", middleware.AdminOrModeratorOnly(), databaseHandler.UpdateDatabase)
		environments.DELETE("/:id/databases/:db_id", middleware.AdminOrModeratorOnly(), databaseHandler.DeleteDatabase)
		environments.POST("/:id/databases/:db_id/test", middleware.AdminOrModeratorOnly(), databaseHandler.TestConnection)
		environments.POST("/:id/databases/test", middleware.AdminOnly(), databaseHandler.TestConnectionBeforeCreate)
	}

	// Admin endpoints
	admin := api.Group("/admin")
	{
		admin.POST("/promote/:email", adminHandler.PromoteUserToAdmin)
		admin.POST("/first/:email", adminHandler.CreateFirstAdmin)
		admin.GET("/users", adminHandler.GetUsers)
		admin.POST("/users", adminHandler.CreateUser)
		admin.PUT("/users/:id", adminHandler.UpdateUser)
		admin.PUT("/users/:id/roles", adminHandler.UpdateUserRole)
		admin.DELETE("/users/:id", adminHandler.DeleteUser)

		// License management (admin only)
		admin.POST("/license", licenseHandler.ActivateLicense)
		admin.DELETE("/license", licenseHandler.RemoveLicense)

		// Branding settings (enterprise only)
		admin.GET("/branding", middleware.RequireFeature(licenseService, licensing.FeatureCustomBranding), licenseHandler.GetBrandingSettings)
		admin.PUT("/branding", middleware.RequireFeature(licenseService, licensing.FeatureCustomBranding), licenseHandler.UpdateBrandingSettings)

		// SSO settings endpoints (Pro+)
		admin.GET("/sso/settings", middleware.RequireFeature(licenseService, licensing.FeatureSSOGoogle), ssoHandler.GetSSOSettings)
		admin.PUT("/sso/settings/:provider", middleware.RequireFeature(licenseService, licensing.FeatureSSOGoogle), ssoHandler.UpdateSSOSettings)

		// Slack settings endpoints (Pro+)
		admin.GET("/slack/settings", middleware.RequireFeature(licenseService, licensing.FeatureSlackIntegration), slackSettingsHandler.GetSlackSettings)
		admin.PUT("/slack/settings", middleware.RequireFeature(licenseService, licensing.FeatureSlackIntegration), slackSettingsHandler.UpsertSlackSettings)

		// SQL validation rules endpoints (Pro+)
		admin.GET("/sql-validation/catalog", middleware.RequireFeature(licenseService, licensing.FeatureSQLValidation), sqlValidationHandler.GetSQLReviewCatalog)
		admin.GET("/sql-validation/rules", middleware.RequireFeature(licenseService, licensing.FeatureSQLValidation), sqlValidationHandler.GetSQLValidationRules)
		admin.PUT("/sql-validation/groups/:id", middleware.RequireFeature(licenseService, licensing.FeatureSQLValidation), sqlValidationHandler.UpdateSQLValidationGroup)
		admin.PUT("/sql-validation/rules/:id", middleware.RequireFeature(licenseService, licensing.FeatureSQLValidation), sqlValidationHandler.UpdateSQLValidationRule)
	}

	// Protected auth endpoints
	authProtected := api.Group("/auth")
	{
		authProtected.PUT("/update-password", authHandler.UpdatePassword)
	}

	// Swagger documentation
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	log.Printf("Server starting on port %s", cfg.ServerPort)
	log.Println("DEBUG: About to create HTTP server")

	// Create HTTP server with security timeouts
	srv := &http.Server{
		Addr:              cfg.GetServerAddr(),
		Handler:           r,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Println("DEBUG: About to start server in goroutine")
	// Start server in a goroutine
	go func() {
		log.Println("DEBUG: Server goroutine starting")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("Failed to start server:", err)
		}
		log.Println("DEBUG: Server goroutine exited")
	}()

	log.Println("DEBUG: About to setup signal handling")
	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	log.Println("Signal handler registered - server ready for shutdown")
	log.Println("DEBUG: Waiting for quit signal")
	<-quit
	log.Println("Shutting down server...")

	// The context is used to inform the server it has 5 seconds to finish
	// the request it is currently handling
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatal("Server forced to shutdown:", err)
	}

	log.Println("Server exited")
}
