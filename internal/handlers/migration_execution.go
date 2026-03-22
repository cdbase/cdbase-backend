package handlers

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"db-flow-backend/internal/models"
	"db-flow-backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type MigrationExecutionHandler struct {
	db              MigrationExecutionDatabase
	dbmateService   *services.DbmateService
	encryptionKey   []byte
	activityHandler *ActivityHandler
	slackService    *services.SlackService
}

type MigrationExecutionDatabase interface {
	GetMigrationByID(ctx context.Context, id string) (*models.MigrationWithAuthor, error)
	GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error)
	GetDatabase(ctx context.Context, environmentID string, databaseID string) (*models.Database, error)
	GetMigrationDeployments(ctx context.Context, migrationID string) ([]models.MigrationDeploymentWithEnvironment, error)
	CreateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error
	UpdateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error
	GetDatabasesByEnvironment(ctx context.Context, environmentID string) ([]models.Database, error)
	GetSlackSettings(ctx context.Context) (*models.SlackSettings, error)
	GetUserByID(ctx context.Context, id string) (*models.User, error)
	GetSQLValidationRuleGroupsWithRules(ctx context.Context, databaseType *string) ([]models.SQLValidationRuleGroupWithRules, error)
}

func NewMigrationExecutionHandler(db MigrationExecutionDatabase, dbmateService *services.DbmateService, encryptionKey []byte, activityHandler *ActivityHandler, slackService *services.SlackService) *MigrationExecutionHandler {
	return &MigrationExecutionHandler{
		db:              db,
		dbmateService:   dbmateService,
		encryptionKey:   encryptionKey,
		activityHandler: activityHandler,
		slackService:    slackService,
	}
}

// Helper functions for password encryption
func (h *MigrationExecutionHandler) decryptPassword(ciphertext string) (string, error) {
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

// ApplyMigration godoc
// @Summary Apply migration to database
// @Description Apply a migration to the specified database
// @Tags migrations
// @Accept json
// @Security BearerAuth
// @Param migration_id path string true "Migration ID"
// @Param env_id path string true "Environment ID"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/{migration_id}/apply/{env_id} [post]
func (h *MigrationExecutionHandler) ApplyMigration(c *gin.Context) {
	log.Printf("SECURITY: ApplyMigration called for migration %s, environment %s", c.Param("id"), c.Param("env_id"))

	migrationID := c.Param("id")
	environmentID := c.Param("env_id")

	var req struct {
		DatabaseName string `json:"database_name"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("ERROR: Failed to bind request JSON in ApplyMigration: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Get migration details
	migration, err := h.db.GetMigrationByID(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Migration not found"})
		return
	}

	// Get existing deployments
	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve migration deployments"})
		return
	}

	var approvedDeployment *models.MigrationDeployment
	var targetDatabase *models.Database

	// Debug: log all deployments for this migration
	log.Printf("DEBUG ApplyMigration: Found %d deployments for migration %s", len(deployments), migrationID)
	for i, dep := range deployments {
		dbIDStr := "<nil>"
		if dep.DatabaseID != nil {
			dbIDStr = dep.DatabaseID.String()
		}
		dbName := "<nil>"
		if dep.Database != nil {
			dbName = dep.Database.Name
		}
		log.Printf("DEBUG ApplyMigration: deployment[%d] ID=%s envID=%s dbID=%s dbName=%s status=%s",
			i, dep.ID, dep.EnvironmentID, dbIDStr, dbName, dep.Status)
	}
	log.Printf("DEBUG ApplyMigration: Looking for envID=%s, req.DatabaseName=%q", environmentID, req.DatabaseName)

	// Strategy 1: If database_name provided, try to find specific deployment
	if req.DatabaseName != "" {
		// Get databases in the target environment
		databases, err := h.db.GetDatabasesByEnvironment(c.Request.Context(), environmentID)
		if err != nil {
			log.Printf("ERROR: Failed to get databases for environment %s: %v", environmentID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get databases for environment"})
			return
		}

		// Find database with matching name
		for _, db := range databases {
			if db.Name == req.DatabaseName {
				targetDatabase = &db
				break
			}
		}

		log.Printf("DEBUG ApplyMigration Strategy1: targetDatabase found=%v", targetDatabase != nil)
		if targetDatabase != nil {
			log.Printf("DEBUG ApplyMigration Strategy1: targetDatabase ID=%s Name=%s", targetDatabase.ID, targetDatabase.Name)
			// Find deployment for this specific database
			for _, dep := range deployments {
				envMatch := dep.EnvironmentID.String() == environmentID
				dbIDNotNil := dep.DatabaseID != nil
				dbMatch := dbIDNotNil && dep.DatabaseID.String() == targetDatabase.ID.String()
				log.Printf("DEBUG ApplyMigration Strategy1: checking dep ID=%s envMatch=%v dbIDNotNil=%v dbMatch=%v status=%s",
					dep.ID, envMatch, dbIDNotNil, dbMatch, dep.Status)
				if envMatch && dbIDNotNil && dbMatch {
					switch dep.Status {
					case models.StatusApproved:
						log.Printf("DEBUG ApplyMigration Strategy1: FOUND approved deployment %s", dep.ID)
						approvedDeployment = &dep.MigrationDeployment
					case models.StatusApplied:
						c.JSON(http.StatusBadRequest, gin.H{"error": "Migration already applied"})
						return
					default:
						log.Printf("DEBUG ApplyMigration Strategy1: deployment %s has non-approved status: %s", dep.ID, dep.Status)
					}
					break
				}
			}
		}
	}

	// Strategy 2: If no specific deployment found yet (or database_name not provided),
	// find ANY approved deployment for this environment
	if approvedDeployment == nil {
		log.Printf("DEBUG ApplyMigration Strategy2: no approved deployment from Strategy1, trying fallback")
		for _, dep := range deployments {
			envMatch := dep.EnvironmentID.String() == environmentID
			log.Printf("DEBUG ApplyMigration Strategy2: dep ID=%s envMatch=%v status=%s",
				dep.ID, envMatch, dep.Status)
			if envMatch && dep.Status == models.StatusApproved {
				log.Printf("DEBUG ApplyMigration Strategy2: FOUND approved deployment %s", dep.ID)
				approvedDeployment = &dep.MigrationDeployment
				if dep.Database != nil {
					targetDatabase = dep.Database
				}
				break
			}
		}
	}

	if approvedDeployment == nil {
		log.Printf("SECURITY: No approved deployment found for migration %s in environment %s. Total deployments checked: %d", migrationID, environmentID, len(deployments))
		c.JSON(http.StatusForbidden, gin.H{"error": "Migration must be approved before applying"})
		return
	}

	if targetDatabase == nil {
		// If we found a deployment but somehow don't have the database object, try to fetch it
		if approvedDeployment.DatabaseID != nil {
			db, err := h.db.GetDatabase(c.Request.Context(), environmentID, approvedDeployment.DatabaseID.String())
			if err == nil {
				targetDatabase = db
			}
		}
	}

	if targetDatabase == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not identify target database for execution"})
		return
	}

	log.Printf("Migration %s approved deployment found: %s, target DB: %s", migrationID, approvedDeployment.ID, targetDatabase.Name)

	// Decrypt the password for dbmate
	if targetDatabase.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Database password is not configured. Please update the database with a password."})
		return
	}

	decryptedPassword, err := h.decryptPassword(targetDatabase.Password)
	if err != nil {
		log.Printf("Password decryption failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to decrypt database password"})
		return
	}

	// Validate decrypted password
	if decryptedPassword == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Decrypted password is empty"})
		return
	}

	targetDatabase.Password = decryptedPassword

	// Validate migration first
	ruleGroups, err := h.db.GetSQLValidationRuleGroupsWithRules(c.Request.Context(), &targetDatabase.DatabaseType)
	if err != nil {
		log.Printf("Migration validation rules load error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load SQL validation rules"})
		return
	}

	validationError := validateSQLWithRules(migration.SQL, ruleGroups)
	if validationError != "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Migration validation failed",
			"details": validationError,
		})
		return
	}

	// Apply migration using dbmate
	log.Printf("Applying migration %s to database %s (SSL mode: %s)", migration.ID, targetDatabase.Name, targetDatabase.SSLMode)
	result, err := h.dbmateService.ApplyMigration(&migration.Migration, nil, targetDatabase)
	if err != nil {
		log.Printf("Migration application error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("Failed to apply migration: %v", err)})
		return
	}

	// Update deployment status
	userID, exists := c.Get("user_id")
	if result.Success {
		executionTime := int(result.ExecutionTime.Milliseconds())
		approvedDeployment.ExecutionTime = &executionTime
		approvedDeployment.Status = models.StatusApplied
		approvedDeployment.AppliedAt = &[]time.Time{time.Now()}[0]
		if exists {
			approvedDeployment.AppliedBy = uuidPtr(uuid.MustParse(userID.(string)))
		}

		// Log activity
		if h.activityHandler != nil {
			details := map[string]interface{}{
				"environment_id": environmentID,
				"database_name":  targetDatabase.Name,
				"status":         "success",
				"execution_time": result.ExecutionTime.Milliseconds(),
			}
			detailsJSON, _ := json.Marshal(details)
			detailsStr := string(detailsJSON)

			userIDUUID := uuid.Nil
			if exists {
				userIDUUID = uuid.MustParse(userID.(string))
			}

			// Log the activity
			if err := h.activityHandler.LogActivity(c.Request.Context(), userIDUUID, models.ActivityApplyMigration, "migration", migrationID, detailsStr, c); err != nil {
				log.Printf("Failed to log activity: %v", err)
			}
		}

		// Send Slack notification
		if h.slackService != nil {
			slackSettings, err := h.db.GetSlackSettings(c.Request.Context())
			if err == nil {
				var userEmail string
				if exists {
					userIDStr := userID.(string)
					user, err := h.db.GetUserByID(c.Request.Context(), userIDStr)
					if err == nil {
						userEmail = user.Email
					} else {
						userEmail = userIDStr // Fallback to ID
					}
				}

				// Get environment name
				envName := environmentID
				if env, err := h.db.GetEnvironmentByID(c.Request.Context(), environmentID); err == nil {
					envName = env.Name
				}

				if err := h.slackService.SendMigrationNotification(
					c.Request.Context(),
					slackSettings,
					services.NotificationApplyMigration,
					migration,
					userEmail,
					envName,
					targetDatabase.Name,
				); err != nil {
					log.Printf("Failed to send Slack apply_migration notification: %v", err)
				}
			}
		}
	} else {
		approvedDeployment.Status = models.StatusFailed
		approvedDeployment.ErrorMessage = &result.Error

		// Send Slack notification for failure
		if h.slackService != nil {
			slackSettings, err := h.db.GetSlackSettings(c.Request.Context())
			if err == nil {
				var userEmail string
				if exists {
					userIDStr := userID.(string)
					user, err := h.db.GetUserByID(c.Request.Context(), userIDStr)
					if err == nil {
						userEmail = user.Email
					} else {
						userEmail = userIDStr // Fallback to ID
					}
				}

				// Get environment name
				envName := environmentID
				if env, err := h.db.GetEnvironmentByID(c.Request.Context(), environmentID); err == nil {
					envName = env.Name
				}

				if err := h.slackService.SendMigrationNotification(
					c.Request.Context(),
					slackSettings,
					services.NotificationFailMigration,
					migration,
					userEmail,
					envName,
					targetDatabase.Name,
				); err != nil {
					log.Printf("Failed to send Slack fail_migration notification: %v", err)
				}
			}
		}
	}

	if err := h.db.UpdateMigrationDeployment(c.Request.Context(), approvedDeployment); err != nil {
		// Log error but don't fail the response since migration was applied
		// In production, this should be logged and monitored
		log.Printf("Failed to update migration deployment status: %v", err)
	} else {
		log.Printf("Updated deployment status: %s -> %s", approvedDeployment.ID, approvedDeployment.Status)
	}

	// Return response to client
	c.JSON(http.StatusOK, gin.H{
		"success":        result.Success,
		"output":         result.Output,
		"execution_time": result.ExecutionTime.Milliseconds(),
	})
}

type sqlValidationResult struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Line     *int   `json:"line,omitempty"`
}

func validateSQLWithRules(sql string, groups []models.SQLValidationRuleGroupWithRules) string {
	results := RunSQLReview(sql, groups)
	log.Printf("DEBUG validateSQLWithRules: %d rule groups, %d results for SQL: %q", len(groups), len(results), sql)
	for i, r := range results {
		log.Printf("DEBUG validateSQLWithRules: result[%d] severity=%q message=%q line=%v", i, r.Severity, r.Message, r.Line)
	}
	for _, r := range results {
		s := strings.ToLower(strings.TrimSpace(r.Severity))
		if s == "error" || s == "" {
			if r.Line != nil {
				return fmt.Sprintf("%s at line %d", r.Message, *r.Line)
			}
			return r.Message
		}
	}
	return ""
}

// RollbackMigration godoc
// @Summary Rollback migration from environment
// @Description Rollback the last applied database migration from a specific environment
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Migration ID"
// @Param env_id path string true "Environment ID"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/{id}/rollback/{env_id} [post]
func (h *MigrationExecutionHandler) RollbackMigration(c *gin.Context) {
	migrationID := c.Param("id")
	environmentID := c.Param("env_id")
	databaseID := c.Param("db_id")

	// Get migration details
	migration, err := h.db.GetMigrationByID(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Migration not found"})
		return
	}

	// Get environment details
	environment, err := h.db.GetEnvironmentByID(c.Request.Context(), environmentID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Environment not found"})
		return
	}

	// Get specific database for this migration
	database, err := h.db.GetDatabase(c.Request.Context(), environmentID, databaseID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Database not found"})
		return
	}

	// Verify database belongs to the specified environment
	if database.EnvironmentID.String() != environmentID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Database does not belong to this environment"})
		return
	}

	// Decrypt the password for dbmate
	decryptedPassword, err := h.decryptPassword(database.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to decrypt database password"})
		return
	}
	database.Password = decryptedPassword

	// Rollback migration using dbmate
	result, err := h.dbmateService.RollbackMigration(&migration.Migration, environment, database)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to rollback migration"})
		return
	}

	// Update deployment status
	deployment := &models.MigrationDeployment{
		MigrationID:   migration.ID,
		EnvironmentID: environment.ID,
		Status:        models.StatusPending, // Reset to pending after rollback
	}

	if err := h.db.UpdateMigrationDeployment(c.Request.Context(), deployment); err != nil {
		// Log error but don't fail the response
		log.Printf("Failed to update migration deployment after rollback: %v", err)
	}

	response := gin.H{
		"success":        result.Success,
		"output":         result.Output,
		"execution_time": result.ExecutionTime.Milliseconds(),
	}

	if !result.Success {
		response["error"] = result.Error
		c.JSON(http.StatusInternalServerError, response)
	} else {
		c.JSON(http.StatusOK, response)
	}
}

// GetMigrationStatus godoc
// @Summary Get migration status for environment
// @Description Get the current migration status for a specific environment
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param env_id path string true "Environment ID"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/status/{env_id} [get]
func (h *MigrationExecutionHandler) GetMigrationStatus(c *gin.Context) {
	environmentID := c.Param("env_id")

	// Get database for this environment
	databases, err := h.db.GetDatabasesByEnvironment(c.Request.Context(), environmentID)
	if err != nil || len(databases) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No database configured for this environment"})
		return
	}

	database := databases[0]

	// Get migration status using dbmate
	result, err := h.dbmateService.GetMigrationStatus(&database)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get migration status"})
		return
	}

	response := gin.H{
		"success": result.Success,
		"output":  result.Output,
	}

	if !result.Success {
		response["error"] = result.Error
		c.JSON(http.StatusInternalServerError, response)
	} else {
		c.JSON(http.StatusOK, response)
	}
}
