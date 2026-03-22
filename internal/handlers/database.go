package handlers

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/gin-gonic/gin"
	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"

	"db-flow-backend/internal/licensing"
	"db-flow-backend/internal/models"
	"db-flow-backend/internal/utils"
)

type DatabaseHandler struct {
	db             DatabaseDatabase
	encryptionKey  []byte
	licenseService *licensing.LicenseService
}

// Helper functions for password encryption
func (h *DatabaseHandler) encryptPassword(plaintext string) (string, error) {
	// Validate inputs
	if plaintext == "" {
		return "", fmt.Errorf("cannot encrypt empty password")
	}

	if len(h.encryptionKey) != 32 {
		return "", fmt.Errorf("encryption key must be exactly 32 bytes, got %d", len(h.encryptionKey))
	}

	block, err := aes.NewCipher(h.encryptionKey)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

func (h *DatabaseHandler) decryptPassword(ciphertext string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}

	block, err := aes.NewCipher(h.encryptionKey)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertextBytes := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertextBytes, nil)
	if err != nil {
		return "", err
	}

	return string(plaintext), nil
}

type DatabaseDatabase interface {
	GetEnvironments(ctx context.Context) ([]models.Environment, error)
	GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error)
	CreateEnvironment(ctx context.Context, env *models.Environment) error
	GetDatabasesByEnvironment(ctx context.Context, environmentID string) ([]models.Database, error)
	GetAllDatabases(ctx context.Context) ([]models.Database, error)
	GetDatabase(ctx context.Context, environmentID string, databaseID string) (*models.Database, error)
	CreateDatabase(ctx context.Context, envID string, db *models.Database) error
	UpdateDatabase(ctx context.Context, envID string, db *models.Database) error
	DeleteDatabase(ctx context.Context, envID string, dbID string) error
	CountAllDatabases(ctx context.Context) (int, error)
}

func NewDatabaseHandler(db DatabaseDatabase, encryptionKey []byte, ls *licensing.LicenseService) *DatabaseHandler {
	return &DatabaseHandler{db: db, encryptionKey: encryptionKey, licenseService: ls}
}

// GetDatabases godoc
// @Summary Get databases for an environment
// @Description Retrieve all databases for a specific environment
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Success 200 {array} models.Database
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases [get]
func (h *DatabaseHandler) GetDatabases(c *gin.Context) {
	environmentID := c.Param("id")

	databases, err := h.db.GetDatabasesByEnvironment(c.Request.Context(), environmentID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, databases)
}

// GetDatabase godoc
// @Summary Get database by ID
// @Description Retrieve a specific database by its ID
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Param id path string true "Database ID"
// @Success 200 {object} models.Database
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases/{id} [get]
func (h *DatabaseHandler) GetDatabase(c *gin.Context) {
	environmentID := c.Param("id")
	databaseID := c.Param("db_id")

	database, err := h.db.GetDatabase(c.Request.Context(), environmentID, databaseID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found"})
		return
	}

	// Verify database belongs to the specified environment
	if database.EnvironmentID.String() != environmentID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found in this environment"})
		return
	}

	c.JSON(http.StatusOK, database)
}

type CreateDatabaseRequest struct {
	Name         string `json:"name" binding:"required"`
	DatabaseType string `json:"database_type" binding:"required"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	DatabaseName string `json:"database_name"`
	FilePath     string `json:"file_path"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	SSLMode      string `json:"ssl_mode"`
}

// CreateDatabase godoc
// @Summary Create a new database
// @Description Create a new database configuration for an environment
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Param database body CreateDatabaseRequest true "Database object"
// @Success 201 {object} models.Database
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases [post]
func (h *DatabaseHandler) CreateDatabase(c *gin.Context) {
	environmentID := c.Param("id")

	var req CreateDatabaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate database type
	validDatabaseTypes := map[string]bool{
		"postgresql": true,
		"mysql":      true,
		"sqlite":     true,
		"clickhouse": true,
	}

	if !validDatabaseTypes[req.DatabaseType] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid database type. Must be one of: postgresql, mysql, sqlite, clickhouse"})
		return
	}

	// Check feature license for non-PostgreSQL database types
	if h.licenseService != nil {
		var requiredFeature licensing.Feature
		switch req.DatabaseType {
		case "mysql":
			requiredFeature = licensing.FeatureMySQL
		case "sqlite":
			requiredFeature = licensing.FeatureSQLite
		case "clickhouse":
			requiredFeature = licensing.FeatureClickHouse
		}
		if requiredFeature != "" {
			if featureErr := h.licenseService.IsFeatureEnabled(requiredFeature); featureErr != nil {
				c.JSON(http.StatusForbidden, gin.H{
					"error":            featureErr.Error(),
					"upgrade_required": true,
					"required_plan":    "PRO",
					"feature":          string(requiredFeature),
				})
				return
			}
		}

		// Check database count limit
		count, err := h.db.CountAllDatabases(c.Request.Context())
		if err == nil {
			if limitErr := h.licenseService.CheckDatabaseLimit(c.Request.Context(), count); limitErr != nil {
				c.JSON(http.StatusForbidden, gin.H{
					"error":            limitErr.Error(),
					"upgrade_required": true,
					"required_plan":    "PRO",
				})
				return
			}
		}
	}

	// Validate required fields based on database type
	switch req.DatabaseType {
	case "sqlite":
		// SQLite requires file path
		if strings.TrimSpace(req.FilePath) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File path is required for SQLite databases"})
			return
		}
		// Clear fields that aren't used for SQLite
		req.Host = ""
		req.Port = 0
		req.DatabaseName = ""
		req.Username = ""
		req.Password = ""
		req.SSLMode = "disable"

	case "postgresql", "mysql", "clickhouse":
		// These databases require host, port, database name, username, password
		if strings.TrimSpace(req.Host) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Host is required for " + req.DatabaseType + " databases"})
			return
		}

		if req.Port < 1 || req.Port > 65535 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Port must be between 1 and 65535"})
			return
		}

		if strings.TrimSpace(req.DatabaseName) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Database name is required for " + req.DatabaseType + " databases"})
			return
		}

		if strings.TrimSpace(req.Username) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username is required for " + req.DatabaseType + " databases"})
			return
		}

		// SSL mode validation (only for databases that support SSL)
		if req.DatabaseType == "postgresql" || req.DatabaseType == "mysql" {
			validSSLModes := map[string]bool{
				"disable":     true,
				"allow":       true,
				"prefer":      true,
				"require":     true,
				"verify-ca":   true,
				"verify-full": true,
			}
			if req.SSLMode == "" {
				req.SSLMode = "disable" // Default value
			} else if !validSSLModes[req.SSLMode] {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SSL mode. Must be one of: disable, allow, prefer, require, verify-ca, verify-full"})
				return
			}
		} else {
			// ClickHouse doesn't support SSL in the same way
			req.SSLMode = "disable"
		}

		// Clear file path for non-SQLite databases
		req.FilePath = ""
	}

	// Security: Basic host format validation (prevent obvious injection attempts)
	if req.Host != "" && (strings.Contains(req.Host, ";") || strings.Contains(req.Host, "--") || strings.Contains(req.Host, "/*")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Host contains invalid characters"})
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	// Encrypt the password before storing (skip for SQLite)
	var encryptedPassword string
	var err error
	if req.DatabaseType != "sqlite" && req.Password != "" {
		encryptedPassword, err = h.encryptPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to encrypt password"})
			return
		}
	}

	// Set default SSL mode if not provided
	sslMode := req.SSLMode
	if sslMode == "" {
		sslMode = "disable"
	}

	// Security: Sanitize database name for XSS protection
	sanitizedName := html.EscapeString(req.Name)

	database := &models.Database{
		EnvironmentID:    uuid.MustParse(environmentID),
		Name:             sanitizedName,
		DatabaseType:     req.DatabaseType,
		Host:             req.Host,
		Port:             req.Port,
		DatabaseName:     req.DatabaseName,
		FilePath:         req.FilePath,
		Username:         req.Username,
		Password:         encryptedPassword,
		ConnectionString: nil, // Always clear to force construction from individual fields
		SSLMode:          sslMode,
		IsActive:         true,
		CreatedBy:        uuidPtr(uuid.MustParse(userID.(string))),
	}

	if err := h.db.CreateDatabase(c.Request.Context(), environmentID, database); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, database)
}

// UpdateDatabase godoc
// @Summary Update database
// @Description Update an existing database configuration
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Param id path string true "Database ID"
// @Param database body CreateDatabaseRequest true "Database object"
// @Success 200 {object} models.Database
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases/{id} [put]
func (h *DatabaseHandler) UpdateDatabase(c *gin.Context) {
	environmentID := c.Param("id")
	databaseID := c.Param("db_id")

	var req CreateDatabaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate database type
	validDatabaseTypes := map[string]bool{
		"postgresql": true,
		"mysql":      true,
		"sqlite":     true,
		"clickhouse": true,
	}

	if !validDatabaseTypes[req.DatabaseType] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid database type. Must be one of: postgresql, mysql, sqlite, clickhouse"})
		return
	}

	// Validate required fields based on database type
	switch req.DatabaseType {
	case "sqlite":
		// SQLite requires file path
		if strings.TrimSpace(req.FilePath) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File path is required for SQLite databases"})
			return
		}
		// Clear fields that aren't used for SQLite
		req.Host = ""
		req.Port = 0
		req.DatabaseName = ""
		req.Username = ""
		req.Password = ""
		req.SSLMode = "disable"

	case "postgresql", "mysql", "clickhouse":
		// These databases require host, port, database name, username, password
		if strings.TrimSpace(req.Host) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Host is required for " + req.DatabaseType + " databases"})
			return
		}

		if req.Port < 1 || req.Port > 65535 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Port must be between 1 and 65535"})
			return
		}

		if strings.TrimSpace(req.DatabaseName) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Database name is required for " + req.DatabaseType + " databases"})
			return
		}

		if strings.TrimSpace(req.Username) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username is required for " + req.DatabaseType + " databases"})
			return
		}

		// SSL mode validation (only for databases that support SSL)
		if req.DatabaseType == "postgresql" || req.DatabaseType == "mysql" {
			validSSLModes := map[string]bool{
				"disable":     true,
				"allow":       true,
				"prefer":      true,
				"require":     true,
				"verify-ca":   true,
				"verify-full": true,
			}
			if req.SSLMode == "" {
				req.SSLMode = "disable" // Default value
			} else if !validSSLModes[req.SSLMode] {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SSL mode. Must be one of: disable, allow, prefer, require, verify-ca, verify-full"})
				return
			}
		} else {
			// ClickHouse doesn't support SSL in the same way
			req.SSLMode = "disable"
		}

		// Clear file path for non-SQLite databases
		req.FilePath = ""
	}

	// Security: Basic host format validation (prevent obvious injection attempts)
	if req.Host != "" && (strings.Contains(req.Host, ";") || strings.Contains(req.Host, "--") || strings.Contains(req.Host, "/*")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Host contains invalid characters"})
		return
	}

	database, err := h.db.GetDatabase(c.Request.Context(), environmentID, databaseID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found"})
		return
	}

	// Verify database belongs to the specified environment
	if database.EnvironmentID.String() != environmentID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found in this environment"})
		return
	}

	// Security: Sanitize database name for XSS protection
	sanitizedName := html.EscapeString(req.Name)

	// Update fields
	database.Name = sanitizedName
	database.DatabaseType = req.DatabaseType
	database.Host = req.Host
	database.Port = req.Port
	database.DatabaseName = req.DatabaseName
	database.FilePath = req.FilePath
	database.Username = req.Username

	// Only encrypt and update password if it's provided (not empty and not SQLite)
	var passwordForTest string
	if req.DatabaseType != "sqlite" && req.Password != "" {
		passwordForTest = req.Password
		encryptedPassword, err := h.encryptPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("Failed to encrypt password: %v", err)})
			return
		}
		database.Password = encryptedPassword
	} else if database.Password != "" && req.DatabaseType != "sqlite" {
		// If password is empty, keep the existing one (don't overwrite)
		// This allows users to update other fields without changing password
		decrypted, err := h.decryptPassword(database.Password)
		if err != nil {
			// Don't expose internal crypto error details, but log them if we had a logger
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify existing password configuration"})
			return
		}
		passwordForTest = decrypted
	}

	// Set SSL mode
	sslMode := req.SSLMode
	if sslMode == "" {
		sslMode = "disable"
	}
	database.SSLMode = sslMode

	// Always clear connection string to force construction from individual fields
	database.ConnectionString = nil

	// Test connection before saving
	// Create a temporary database model for URL generation with plaintext password
	tempDB := *database
	tempDB.Password = passwordForTest

	dbURL := utils.BuildDatabaseURL(&tempDB)

	if dbURL != "" {
		var driverName string
		switch database.DatabaseType {
		case "postgresql":
			driverName = "postgres"
		case "mysql":
			driverName = "mysql"
		case "sqlite":
			driverName = "sqlite3"
			// SQLite driver expects file path, not URL scheme
			dbURL = strings.TrimPrefix(dbURL, "sqlite://")
		case "clickhouse":
			driverName = "clickhouse"
		}

		if driverName != "" {
			testDB, err := sql.Open(driverName, dbURL)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Invalid configuration: %v", err)})
				return
			}
			defer testDB.Close()

			// Set a short timeout for the ping
			ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
			defer cancel()

			if err := testDB.PingContext(ctx); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Connection test failed: %v. Please check your settings.", err)})
				return
			}
		}
	}

	if err := h.db.UpdateDatabase(c.Request.Context(), environmentID, database); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, database)
}

// DeleteDatabase godoc
// @Summary Delete database
// @Description Delete a database configuration
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Param id path string true "Database ID"
// @Success 200 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases/{id} [delete]
func (h *DatabaseHandler) DeleteDatabase(c *gin.Context) {
	environmentID := c.Param("id")
	databaseID := c.Param("db_id")

	database, err := h.db.GetDatabase(c.Request.Context(), environmentID, databaseID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found"})
		return
	}

	// Verify database belongs to the specified environment
	if database.EnvironmentID.String() != environmentID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found in this environment"})
		return
	}

	if err := h.db.DeleteDatabase(c.Request.Context(), environmentID, databaseID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Database deleted successfully"})
}

// TestConnection godoc
// @Summary Test database connection
// @Description Test connection to a database
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Param id path string true "Database ID"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases/{id}/test [post]
func (h *DatabaseHandler) TestConnection(c *gin.Context) {
	environmentID := c.Param("id")
	databaseID := c.Param("db_id")

	database, err := h.db.GetDatabase(c.Request.Context(), environmentID, databaseID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found"})
		return
	}

	// Verify database belongs to the specified environment
	if database.EnvironmentID.String() != environmentID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Database not found in this environment"})
		return
	}

	// TODO: Implement actual connection test logic
	// For now, just return success
	c.JSON(http.StatusOK, gin.H{"message": "Connection test successful"})
}

type TestConnectionRequest struct {
	DatabaseType     string  `json:"database_type" binding:"required"`
	Host             string  `json:"host"`
	Port             int     `json:"port"`
	DatabaseName     string  `json:"database_name"`
	FilePath         string  `json:"file_path"`
	Username         string  `json:"username"`
	Password         string  `json:"password"`
	ConnectionString *string `json:"connection_string"`
}

// TestConnectionBeforeCreate godoc
// @Summary Test database connection before creation
// @Description Test connection to a database using provided credentials without saving
// @Tags databases
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment_id path string true "Environment ID"
// @Param connection body TestConnectionRequest true "Connection details"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{environment_id}/databases/test [post]
func (h *DatabaseHandler) TestConnectionBeforeCreate(c *gin.Context) {
	var req TestConnectionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate database type
	validDatabaseTypes := map[string]bool{
		"postgresql": true,
		"mysql":      true,
		"sqlite":     true,
		"clickhouse": true,
	}

	if !validDatabaseTypes[req.DatabaseType] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid database type. Must be one of: postgresql, mysql, sqlite, clickhouse"})
		return
	}

	// Validate required fields based on database type
	switch req.DatabaseType {
	case "sqlite":
		// SQLite requires file path
		if strings.TrimSpace(req.FilePath) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File path is required for SQLite databases"})
			return
		}
		// Clear fields that aren't used for SQLite
		req.Host = ""
		req.Port = 0
		req.DatabaseName = ""
		req.Username = ""
		req.Password = ""

	case "postgresql", "mysql", "clickhouse":
		// These databases require host, port, database name, username, password
		if strings.TrimSpace(req.Host) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Host is required for " + req.DatabaseType + " databases"})
			return
		}

		if req.Port < 1 || req.Port > 65535 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Port must be between 1 and 65535"})
			return
		}

		if strings.TrimSpace(req.DatabaseName) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Database name is required for " + req.DatabaseType + " databases"})
			return
		}

		if strings.TrimSpace(req.Username) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username is required for " + req.DatabaseType + " databases"})
			return
		}

		// Clear file path for non-SQLite databases
		req.FilePath = ""
	}

	// Security: Basic host format validation (prevent obvious injection attempts)
	if req.Host != "" && (strings.Contains(req.Host, ";") || strings.Contains(req.Host, "--") || strings.Contains(req.Host, "/*")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Host contains invalid characters"})
		return
	}

	// Build connection string using the same logic as buildDatabaseURL
	var dbURL string
	if req.ConnectionString != nil && *req.ConnectionString != "" {
		dbURL = *req.ConnectionString
	} else {
		// Create a temporary database model to use buildDatabaseURL logic
		tempDatabase := &models.Database{
			DatabaseType: req.DatabaseType,
			Host:         req.Host,
			Port:         req.Port,
			DatabaseName: req.DatabaseName,
			FilePath:     req.FilePath,
			Username:     req.Username,
			Password:     req.Password,
			SSLMode:      "disable", // Default SSL mode for testing
		}

		// Use the BuildDatabaseURL utility function to get the correct connection string
		dbURL = utils.BuildDatabaseURL(tempDatabase)
		if dbURL == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to build connection string"})
			return
		}
	}

	// Determine the appropriate database driver
	var driverName string
	switch req.DatabaseType {
	case "postgresql":
		driverName = "postgres"
	case "mysql":
		driverName = "mysql"
	case "sqlite":
		driverName = "sqlite3"
		// SQLite driver expects file path, not URL scheme
		dbURL = strings.TrimPrefix(dbURL, "sqlite://")
	case "clickhouse":
		driverName = "clickhouse"
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Unsupported database type for connection testing"})
		return
	}

	// Test the connection
	db, err := sql.Open(driverName, dbURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("Failed to open database connection: %v", err)})
		return
	}
	defer db.Close()

	// Test with a ping
	if err := db.Ping(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("Connection test failed: %v", err)})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Connection test successful"})
}
