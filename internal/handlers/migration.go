package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"db-flow-backend/internal/models"
	"db-flow-backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/valkdb/postgresparser"
)

type MigrationHandler struct {
	db              MigrationDatabase
	activityHandler *ActivityHandler
	slackService    *services.SlackService
}

type MigrationDatabase interface {
	GetEnvironments(ctx context.Context) ([]models.Environment, error)
	GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error)
	CreateEnvironment(ctx context.Context, env *models.Environment) error
	GetMigrations(ctx context.Context) ([]models.MigrationWithAuthor, error)
	GetMigrationByID(ctx context.Context, id string) (*models.MigrationWithAuthor, error)
	CreateMigration(ctx context.Context, migration *models.Migration) error
	UpdateMigration(ctx context.Context, migration *models.Migration) error
	DeleteMigration(ctx context.Context, id string) error
	GetMigrationDeployments(ctx context.Context, migrationID string) ([]models.MigrationDeploymentWithEnvironment, error)
	CreateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error
	UpdateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error
	GetDatabasesByEnvironment(ctx context.Context, environmentID string) ([]models.Database, error)
	GetSlackSettings(ctx context.Context) (*models.SlackSettings, error)
	GetUserByID(ctx context.Context, id string) (*models.User, error)
	GetSQLValidationRuleGroupsWithRules(ctx context.Context, databaseType *string) ([]models.SQLValidationRuleGroupWithRules, error)
}

func NewMigrationHandler(db MigrationDatabase, activityHandler *ActivityHandler, slackService *services.SlackService) *MigrationHandler {
	return &MigrationHandler{
		db:              db,
		activityHandler: activityHandler,
		slackService:    slackService,
	}
}

// GetMigrations godoc
// @Summary Get all migrations
// @Description Retrieve all migrations with their deployment status
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {array} models.Migration
// @Failure 500 {object} map[string]string
// @Router /migrations [get]
func (h *MigrationHandler) GetMigrations(c *gin.Context) {
	migrations, err := h.db.GetMigrations(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Add migration deployments to each migration
	type MigrationWithDeployments struct {
		models.MigrationWithAuthor
		MigrationDeployments []models.MigrationDeploymentWithEnvironment `json:"migration_deployments"`
	}

	migrationsWithDeployments := make([]MigrationWithDeployments, 0, len(migrations))
	for _, migration := range migrations {
		deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), migration.ID.String())
		if err != nil {
			// Log error but continue with empty deployments
			_ = c.Error(err)
			deployments = []models.MigrationDeploymentWithEnvironment{}
		}

		migrationsWithDeployments = append(migrationsWithDeployments, MigrationWithDeployments{
			MigrationWithAuthor:  migration,
			MigrationDeployments: deployments,
		})
	}

	c.JSON(http.StatusOK, migrationsWithDeployments)
}

// GetMigration godoc
// @Summary Get a migration
// @Description Get a migration by ID
// @Tags migrations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Migration ID"
// @Success 200 {object} models.Migration
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/{id} [get]
func (h *MigrationHandler) GetMigration(c *gin.Context) {
	id := c.Param("id")

	migration, err := h.db.GetMigrationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Migration not found"})
		return
	}

	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Debug: Log deployment data being returned
	log.Printf("DEBUG: GetMigration returning migration %s with %d deployments", id, len(deployments))
	for i, dep := range deployments {
		log.Printf("DEBUG: Deployment %d - ID: %s, Env: %s, Status: %s", i, dep.ID, dep.EnvironmentID, dep.Status)
	}

	response := struct {
		*models.MigrationWithAuthor
		MigrationDeployments []models.MigrationDeploymentWithEnvironment `json:"migration_deployments"`
	}{
		MigrationWithAuthor:  migration,
		MigrationDeployments: deployments,
	}

	c.JSON(http.StatusOK, response)
}

func (h *MigrationHandler) DeleteMigration(c *gin.Context) {
	id := c.Param("id")

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	if err := h.db.DeleteMigration(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if h.activityHandler != nil {
		details := "Removed migration"
		_ = h.activityHandler.LogActivity(
			c.Request.Context(),
			uuid.MustParse(userID.(string)),
			models.ActivityRemoveMigration,
			"migration",
			id,
			details,
			c,
		)
	}

	c.JSON(http.StatusOK, gin.H{"message": "Migration removed"})
}

type UpdateMigrationRequest struct {
	Version      string  `json:"version" binding:"required"`
	Name         string  `json:"name" binding:"required"`
	Description  *string `json:"description"`
	SQL          string  `json:"sql" binding:"required"`
	DatabaseName *string `json:"database_name"`
}

func (h *MigrationHandler) UpdateMigration(c *gin.Context) {
	id := c.Param("id")

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	var req UpdateMigrationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	migration, err := h.db.GetMigrationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Migration not found"})
		return
	}

	oldVersion := migration.Version
	oldName := migration.Name
	oldSQL := migration.SQL
	oldAuthorID := migration.AuthorID.String()
	oldDescription := ""
	if migration.Description != nil {
		oldDescription = *migration.Description
	}
	oldDatabaseName := ""
	if migration.DatabaseName != nil {
		oldDatabaseName = *migration.DatabaseName
	}

	rolesVal, _ := c.Get("roles")
	roles, _ := rolesVal.([]string)
	isPrivileged := false
	for _, r := range roles {
		if r == "admin" || r == "moderator" {
			isPrivileged = true
			break
		}
	}
	if !isPrivileged && migration.AuthorID.String() != userID.(string) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Admin, moderator, or migration owner access required"})
		return
	}

	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, dep := range deployments {
		if dep.Status == models.StatusApplied {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Migration cannot be edited after it has been applied"})
			return
		}
	}

	updated := &models.Migration{
		ID:           migration.ID,
		Version:      req.Version,
		Name:         req.Name,
		Description:  req.Description,
		SQL:          req.SQL,
		DatabaseName: req.DatabaseName,
		AuthorID:     migration.AuthorID,
	}

	editorID := uuid.MustParse(userID.(string))
	if migration.AuthorID != editorID {
		updated.AuthorID = editorID
	}

	if err := h.db.UpdateMigration(c.Request.Context(), updated); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	resetCount := 0
	for _, dep := range deployments {
		if dep.Status != models.StatusApproved && dep.Status != models.StatusFailed && dep.Status != models.StatusRejected {
			continue
		}
		resetCount++
		pending := &models.MigrationDeployment{
			ID:            dep.ID,
			MigrationID:   dep.MigrationID,
			EnvironmentID: dep.EnvironmentID,
			DatabaseID:    dep.DatabaseID,
			Status:        models.StatusPending,
			ApprovedBy:    nil,
			ApprovedAt:    nil,
			AppliedBy:     nil,
			AppliedAt:     nil,
			ExecutionTime: nil,
			ErrorMessage:  nil,
		}
		if err := h.db.UpdateMigrationDeployment(c.Request.Context(), pending); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	if h.activityHandler != nil {
		details := map[string]interface{}{
			"migration_id": id,
			"old": map[string]interface{}{
				"version":       oldVersion,
				"name":          oldName,
				"description":   oldDescription,
				"sql":           oldSQL,
				"database_name": oldDatabaseName,
				"author_id":     oldAuthorID,
			},
			"new": map[string]interface{}{
				"version":       req.Version,
				"name":          req.Name,
				"description":   req.Description,
				"sql":           req.SQL,
				"database_name": req.DatabaseName,
				"author_id":     updated.AuthorID.String(),
			},
			"deployments_reset": resetCount,
		}
		detailsJSON, _ := json.Marshal(details)
		detailsStr := string(detailsJSON)

		if err := h.activityHandler.LogActivity(
			c.Request.Context(),
			uuid.MustParse(userID.(string)),
			models.ActivityChangeMigration,
			"migration",
			id,
			detailsStr,
			c,
		); err != nil {
			log.Printf("Failed to log activity: %v", err)
		}
	}

	refetched, err := h.db.GetMigrationByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	refetchedDeployments, err := h.db.GetMigrationDeployments(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	response := struct {
		*models.MigrationWithAuthor
		MigrationDeployments []models.MigrationDeploymentWithEnvironment `json:"migration_deployments"`
	}{
		MigrationWithAuthor:  refetched,
		MigrationDeployments: refetchedDeployments,
	}

	c.JSON(http.StatusOK, response)
}

type CreateMigrationRequest struct {
	Version      string  `json:"version" binding:"required"`
	Name         string  `json:"name" binding:"required"`
	Description  string  `json:"description"`
	SQL          string  `json:"sql" binding:"required"`
	DatabaseName *string `json:"database_name"`
}

type ValidateMigrationSQLRequest struct {
	SQL           string   `json:"sql" binding:"required"`
	DatabaseType  *string  `json:"database_type"`
	GroupIDs      []string `json:"group_ids"`
	IncludeCommon *bool    `json:"include_common"`
	Debug         *bool    `json:"debug"`
}

// CreateMigration godoc
// @Summary Create a new migration
// @Description Create a new database migration with SQL content
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param migration body models.Migration true "Migration object"
// @Success 201 {object} models.Migration
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations [post]
func (h *MigrationHandler) CreateMigration(c *gin.Context) {
	log.Printf("SECURITY: CreateMigration called")

	var req CreateMigrationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	migration := &models.Migration{
		Version:      req.Version,
		Name:         req.Name,
		Description:  &req.Description,
		SQL:          req.SQL,
		DatabaseName: req.DatabaseName,
		AuthorID:     uuid.MustParse(userID.(string)),
	}

	if err := h.db.CreateMigration(c.Request.Context(), migration); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Log activity
	if h.activityHandler != nil {
		details := "Created migration: " + migration.Name
		_ = h.activityHandler.LogActivity(c.Request.Context(), uuid.MustParse(userID.(string)), models.ActivityCreateMigration, "migration", migration.ID.String(), details, c)
	}

	// Send Slack notification
	if h.slackService != nil {
		slackSettings, err := h.db.GetSlackSettings(c.Request.Context())
		if err == nil {
			userIDStr := userID.(string)
			userEmail := userIDStr // fallback
			if user, err := h.db.GetUserByID(c.Request.Context(), userIDStr); err == nil {
				userEmail = user.Email
			}

			var dbName string
			if migration.DatabaseName != nil {
				dbName = *migration.DatabaseName
			}

			_ = h.slackService.SendMigrationNotification(
				c.Request.Context(),
				slackSettings,
				services.NotificationCreateMigration,
				&models.MigrationWithAuthor{Migration: *migration},
				userEmail,
				"",
				dbName,
			)
		}
	}

	c.JSON(http.StatusCreated, migration)
}

// ValidateMigrationSQL validates raw SQL using DB-driven SQL validation rules.
func (h *MigrationHandler) ValidateMigrationSQL(c *gin.Context) {
	var req ValidateMigrationSQLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	debugEnabled := req.Debug != nil && *req.Debug
	debugInfo := gin.H{}

	sqlText := sanitizeSQLInput(req.SQL)
	if debugEnabled {
		debugInfo["sanitized_sql"] = sqlText
		debugInfo["database_type_raw"] = req.DatabaseType
	}

	if strings.TrimSpace(sqlText) == "" {
		c.JSON(http.StatusOK, gin.H{
			"is_valid": false,
			"results":  []sqlValidationResult{{Severity: "error", Message: "SQL cannot be empty"}},
			"debug":    debugInfo,
		})
		return
	}

	normDBType := normalizeDatabaseType(req.DatabaseType)
	if debugEnabled {
		debugInfo["database_type_normalized"] = normDBType
	}

	if normDBType == "postgresql" {
		log.Printf("[VALIDATE] pg parser starting, sql=%q", sqlText)
		parsed, err := postgresparser.ParseSQL(sqlText)
		if err != nil {
			log.Printf("[VALIDATE] pg parser error: %v", err)
			c.JSON(http.StatusOK, gin.H{
				"is_valid": false,
				"results":  []sqlValidationResult{{Severity: "error", Message: fmt.Sprintf("SQL syntax error: %v", err)}},
				"debug":    debugInfo,
			})
			return
		}

		cmd := strings.ToUpper(strings.TrimSpace(string(parsed.Command)))
		log.Printf("[VALIDATE] pg parser ok, cmd=%q ddlActions=%d", cmd, len(parsed.DDLActions))
		if debugEnabled {
			debugInfo["parser_command"] = string(parsed.Command)
			debugInfo["parser_ddl_actions_len"] = len(parsed.DDLActions)
		}

		if cmd == "" || cmd == "UNKNOWN" {
			log.Printf("[VALIDATE] pg parser: cmd empty/unknown, returning error")
			c.JSON(http.StatusOK, gin.H{
				"is_valid": false,
				"results":  []sqlValidationResult{{Severity: "error", Message: "SQL syntax error: invalid or unsupported statement"}},
				"debug":    debugInfo,
			})
			return
		}

		// postgresparser is an IR extractor and may return DDL even when it cannot extract actions.
		// Treat such cases as invalid/unsupported to avoid false "valid" results.
		if cmd == "DDL" && len(parsed.DDLActions) == 0 {
			log.Printf("[VALIDATE] pg parser: DDL with 0 actions, returning error")
			c.JSON(http.StatusOK, gin.H{
				"is_valid": false,
				"results":  []sqlValidationResult{{Severity: "error", Message: "SQL syntax error: invalid or unsupported DDL statement"}},
				"debug":    debugInfo,
			})
			return
		}
	}

	ruleGroups, err := h.db.GetSQLValidationRuleGroupsWithRules(c.Request.Context(), req.DatabaseType)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load SQL validation rules"})
		return
	}

	filteredGroups, err := filterSQLValidationGroups(ruleGroups, req.GroupIDs, req.IncludeCommon)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Debug: log loaded rules
	{
		totalRules := 0
		var ruleKeys []string
		for _, g := range filteredGroups {
			for _, r := range g.Rules {
				totalRules++
				if r.Enabled {
					ruleKeys = append(ruleKeys, r.Key)
				}
			}
		}
		log.Printf("[VALIDATE] groups=%d totalRules=%d enabledKeys=%v sql=%q", len(filteredGroups), totalRules, ruleKeys, sqlText)
		if debugEnabled {
			debugInfo["groups_count"] = len(filteredGroups)
			debugInfo["total_rules"] = totalRules
			debugInfo["enabled_keys"] = ruleKeys
		}
	}

	// Run built-in review checks
	reviewResults := RunSQLReview(sqlText, filteredGroups)

	log.Printf("[VALIDATE] reviewResults=%d", len(reviewResults))

	type resultItem struct {
		Key      string `json:"key,omitempty"`
		Severity string `json:"severity"`
		Message  string `json:"message"`
		Line     *int   `json:"line,omitempty"`
	}
	allResults := make([]resultItem, 0, len(reviewResults))
	hasErrors := false
	for _, r := range reviewResults {
		allResults = append(allResults, resultItem(r))
		s := strings.ToLower(strings.TrimSpace(r.Severity))
		if s == "error" || s == "" {
			hasErrors = true
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"is_valid": !hasErrors,
		"results":  allResults,
		"debug":    debugInfo,
	})
}

func normalizeDatabaseType(v *string) string {
	if v == nil {
		return ""
	}

	s := strings.ToLower(strings.TrimSpace(*v))
	if s == "" {
		return ""
	}

	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, " ", "")

	// Handle versions/suffixes (e.g. postgresql15, postgres14, pg16)
	if strings.HasPrefix(s, "postgresql") || strings.HasPrefix(s, "postgres") || strings.HasPrefix(s, "pg") {
		return "postgresql"
	}

	switch s {
	case "postgres", "postgresql", "postgre", "pg", "psql":
		return "postgresql"
	default:
		return s
	}
}

func filterSQLValidationGroups(
	groups []models.SQLValidationRuleGroupWithRules,
	groupIDs []string,
	includeCommon *bool,
) ([]models.SQLValidationRuleGroupWithRules, error) {
	includeCommonVal := true
	if includeCommon != nil {
		includeCommonVal = *includeCommon
	}

	if len(groupIDs) == 0 {
		if includeCommonVal {
			return groups, nil
		}

		out := make([]models.SQLValidationRuleGroupWithRules, 0, len(groups))
		for _, g := range groups {
			if strings.ToLower(strings.TrimSpace(g.Scope)) == "common" {
				continue
			}
			out = append(out, g)
		}
		return out, nil
	}

	allowed := make(map[uuid.UUID]struct{}, len(groupIDs))
	for _, raw := range groupIDs {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, fmt.Errorf("invalid group_id: %s", v)
		}
		allowed[id] = struct{}{}
	}

	out := make([]models.SQLValidationRuleGroupWithRules, 0, len(groups))
	for _, g := range groups {
		if !includeCommonVal && strings.ToLower(strings.TrimSpace(g.Scope)) == "common" {
			continue
		}
		if _, ok := allowed[g.ID]; !ok {
			continue
		}
		out = append(out, g)
	}

	return out, nil
}

func sanitizeSQLInput(s string) string {
	v := strings.TrimSpace(s)
	if v == "" {
		return v
	}

	// Normalize literal escape sequences that may arrive from JSON or
	// copy-paste: replace literal two-char sequences \n, \r, \t with
	// their actual whitespace counterparts so downstream analysis works
	// on real newlines.
	v = strings.ReplaceAll(v, `\n`, "\n")
	v = strings.ReplaceAll(v, `\r`, "\r")
	v = strings.ReplaceAll(v, `\t`, "\t")

	// Strip markdown fences: ```sql ... ```
	if strings.HasPrefix(v, "```") {
		lines := strings.Split(v, "\n")
		if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
			lines = lines[1:]
		}
		if len(lines) > 0 {
			last := strings.TrimSpace(lines[len(lines)-1])
			if strings.HasPrefix(last, "```") {
				lines = lines[:len(lines)-1]
			}
		}
		v = strings.TrimSpace(strings.Join(lines, "\n"))
	}

	// Some copy-pastes start with a single "sql" token/line.
	lines := strings.Split(v, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	if len(lines) > 0 {
		first := strings.ToLower(strings.TrimSpace(lines[0]))
		if first == "sql" {
			lines = lines[1:]
		}
	}

	// Some copy-pastes start with "sql " on the same line (e.g. "sql SELECT ...").
	if len(lines) > 0 {
		l0 := strings.TrimSpace(lines[0])
		lower0 := strings.ToLower(l0)
		if strings.HasPrefix(lower0, "sql ") || strings.HasPrefix(lower0, "sql\t") {
			lines[0] = strings.TrimSpace(l0[3:])
		}
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// ApproveMigration godoc
// @Summary Approve migration for environment
// @Description Approve a migration for deployment to a specific environment
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Migration ID"
// @Param env_id path string true "Environment ID"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/{id}/approve/{env_id} [post]
func (h *MigrationHandler) ApproveMigration(c *gin.Context) {
	migrationID := c.Param("id")
	environmentID := c.Param("env_id")

	log.Printf("DEBUG: ApproveMigration called - MigrationID: %s, EnvID: %s", migrationID, environmentID)

	userID, exists := c.Get("user_id")
	if !exists {
		log.Printf("DEBUG: User not authenticated in ApproveMigration")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	log.Printf("DEBUG: User authenticated - UserID: %s", userID.(string))

	// Get migration details to check author
	migration, err := h.db.GetMigrationByID(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Migration not found"})
		return
	}

	// Debug logging
	log.Printf("DEBUG: Self-approval check - Migration AuthorID: %s, UserID: %s", migration.AuthorID.String(), userID.(string))

	// Prevent self-approval
	if migration.AuthorID.String() == userID.(string) {
		log.Printf("DEBUG: Self-approval blocked - User %s trying to approve own migration %s", userID.(string), migrationID)
		c.JSON(http.StatusForbidden, gin.H{"error": "You cannot approve your own migration"})
		return
	}

	// Check if deployment exists and get its current status
	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var existingDeployment *models.MigrationDeploymentWithEnvironment
	log.Printf("DEBUG ApproveMigration: Found %d deployments for migration %s", len(deployments), migrationID)
	for i, dep := range deployments {
		dbIDStr := "<nil>"
		if dep.DatabaseID != nil {
			dbIDStr = dep.DatabaseID.String()
		}
		dbName := "<nil>"
		if dep.Database != nil {
			dbName = dep.Database.Name
		}
		log.Printf("DEBUG ApproveMigration: deployment[%d] ID=%s envID=%s dbID=%s dbName=%s status=%s",
			i, dep.ID, dep.EnvironmentID, dbIDStr, dbName, dep.Status)
		if dep.EnvironmentID.String() == environmentID && existingDeployment == nil {
			existingDeployment = &deployments[i]
			log.Printf("DEBUG ApproveMigration: Selected deployment %s (dbID=%s) for approval", dep.ID, dbIDStr)
		}
	}

	if existingDeployment == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Deployment not found"})
		return
	}

	// Check if deployment can be approved
	if existingDeployment.Status == models.StatusApplied {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Migration already applied"})
		return
	}
	if existingDeployment.Status == models.StatusApproved {
		c.JSON(http.StatusOK, existingDeployment) // Already approved
		return
	}

	deployment := &models.MigrationDeployment{
		ID:            existingDeployment.ID,
		MigrationID:   uuid.MustParse(migrationID),
		EnvironmentID: uuid.MustParse(environmentID),
		Status:        models.StatusApproved,
		ApprovedBy:    uuidPtr(uuid.MustParse(userID.(string))),
	}

	if err := h.db.UpdateMigrationDeployment(c.Request.Context(), deployment); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Log activity
	if h.activityHandler != nil {
		details := "Approved migration for environment: " + existingDeployment.Environment.Name
		_ = h.activityHandler.LogActivity(c.Request.Context(), uuid.MustParse(userID.(string)), models.ActivityApproveMigration, "migration", migrationID, details, c)
	}

	// Send Slack notification
	if h.slackService != nil {
		slackSettings, err := h.db.GetSlackSettings(c.Request.Context())
		if err == nil {
			userIDStr := userID.(string)
			userEmail := userIDStr // fallback
			if user, err := h.db.GetUserByID(c.Request.Context(), userIDStr); err == nil {
				userEmail = user.Email
			}

			_ = h.slackService.SendMigrationNotification(
				c.Request.Context(),
				slackSettings,
				services.NotificationApproveMigration,
				migration,
				userEmail,
				existingDeployment.Environment.Name,
				"",
			)
		}
	}

	c.JSON(http.StatusOK, existingDeployment)
}

// RejectMigration godoc
// @Summary Reject migration for environment
// @Description Reject a migration for deployment to a specific environment
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Migration ID"
// @Param env_id path string true "Environment ID"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/{id}/reject/{env_id} [post]
func (h *MigrationHandler) RejectMigration(c *gin.Context) {
	migrationID := c.Param("id")
	environmentID := c.Param("env_id")

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	// Get migration details to check author
	migration, err := h.db.GetMigrationByID(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Migration not found"})
		return
	}

	// Authorization: allow admins/moderators OR migration owner
	rolesVal, _ := c.Get("roles")
	roles, _ := rolesVal.([]string)
	isPrivileged := false
	for _, r := range roles {
		if r == "admin" || r == "moderator" {
			isPrivileged = true
			break
		}
	}
	if !isPrivileged && migration.AuthorID.String() != userID.(string) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Admin, moderator, or migration owner access required"})
		return
	}

	var req struct {
		Reason string `json:"reason"`
	}
	// Make reason optional - don't require JSON binding
	_ = c.ShouldBindJSON(&req) // Ignore error, reason is optional

	// Find existing deployment first
	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve migration deployments"})
		return
	}

	var existingDeployment *models.MigrationDeployment
	for _, dep := range deployments {
		if dep.EnvironmentID.String() == environmentID {
			existingDeployment = &dep.MigrationDeployment
			break
		}
	}

	if existingDeployment == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Deployment not found"})
		return
	}

	// Update existing deployment
	existingDeployment.Status = models.StatusRejected
	existingDeployment.ErrorMessage = &req.Reason

	if err := h.db.UpdateMigrationDeployment(c.Request.Context(), existingDeployment); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, existingDeployment)
}

func (h *MigrationHandler) ApplyMigration(c *gin.Context) {
	log.Printf("SECURITY: ApplyMigration called (migration.go) for migration %s, environment %s", c.Param("id"), c.Param("env_id"))

	migrationID := c.Param("id")
	environmentID := c.Param("env_id")

	var req struct {
		DatabaseName string `json:"database_name"` // Optional: no binding required
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("ERROR: Failed to bind request JSON in ApplyMigration: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	// Get migration details first
	migration, err := h.db.GetMigrationByID(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve migration details"})
		return
	}

	// Get existing deployments
	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve migration deployments"})
		return
	}

	var approvedDeployment *models.MigrationDeployment
	var databaseNameForLog string

	// Strategy 1: If database_name provided, try to find specific deployment
	if req.DatabaseName != "" {
		databaseNameForLog = req.DatabaseName

		// Get databases in the target environment
		databases, err := h.db.GetDatabasesByEnvironment(c.Request.Context(), environmentID)
		if err != nil {
			log.Printf("ERROR: Failed to get databases for environment %s: %v", environmentID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get databases for environment"})
			return
		}

		// Find database with matching name
		var targetDatabase *models.Database
		for _, db := range databases {
			if db.Name == req.DatabaseName {
				targetDatabase = &db
				break
			}
		}

		if targetDatabase != nil {
			// Find deployment for this specific database
			for _, dep := range deployments {
				if dep.EnvironmentID.String() == environmentID &&
					dep.DatabaseID != nil && dep.DatabaseID.String() == targetDatabase.ID.String() {
					switch dep.Status {
					case models.StatusApproved:
						approvedDeployment = &dep.MigrationDeployment
					case models.StatusApplied:
						c.JSON(http.StatusBadRequest, gin.H{"error": "Migration already applied"})
						return
					}
					break
				}
			}
		}
	}

	// Strategy 2: If no specific deployment found yet (or database_name not provided),
	// find ANY approved deployment for this environment
	if approvedDeployment == nil {
		for _, dep := range deployments {
			if dep.EnvironmentID.String() == environmentID && dep.Status == models.StatusApproved {
				approvedDeployment = &dep.MigrationDeployment
				// Also try to resolve database name for logging/notifications
				if dep.Database != nil {
					databaseNameForLog = dep.Database.Name
				}
				break
			}
		}
	}

	if approvedDeployment == nil {
		log.Printf("SECURITY: No approved deployment found for migration %s in environment %s", migrationID, environmentID)
		c.JSON(http.StatusForbidden, gin.H{"error": "Migration must be approved before applying"})
		return
	}

	// Update the approved deployment with applied status
	approvedDeployment.Status = models.StatusApplied
	approvedDeployment.AppliedBy = uuidPtr(uuid.MustParse(userID.(string)))
	executionTime := 1000
	approvedDeployment.ExecutionTime = &executionTime

	if err := h.db.UpdateMigrationDeployment(c.Request.Context(), approvedDeployment); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Log activity
	if h.activityHandler != nil {
		details := "Applied migration to environment: " + environmentID
		if databaseNameForLog != "" {
			details += ", database: " + databaseNameForLog
		}
		_ = h.activityHandler.LogActivity(c.Request.Context(), uuid.MustParse(userID.(string)), models.ActivityApplyMigration, "migration_deployment", approvedDeployment.ID.String(), details, c)
	}

	// Send Slack notification
	if h.slackService != nil {
		slackSettings, err := h.db.GetSlackSettings(c.Request.Context())
		if err == nil {
			userEmail := userID.(string)
			_ = h.slackService.SendMigrationNotification(
				c.Request.Context(),
				slackSettings,
				services.NotificationApplyMigration,
				migration,
				userEmail,
				environmentID,
				databaseNameForLog,
			)
		}
	}

	log.Printf("Migration %s applied successfully by user %s", migrationID, userID.(string))
	c.JSON(http.StatusOK, approvedDeployment)
}

// CreateMigrationDeployment godoc
// @Summary Create a migration deployment
// @Description Create a new deployment for a migration to an environment and database
// @Tags migrations
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Migration ID"
// @Param deployment body object true "Environment ID and Database ID"
// @Success 201 {object} models.MigrationDeployment
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /migrations/{id}/deploy [post]
func (h *MigrationHandler) CreateMigrationDeployment(c *gin.Context) {
	log.Printf("SECURITY: CreateMigrationDeployment called for migration %s", c.Param("id"))

	migrationID := c.Param("id")

	var req struct {
		EnvironmentID string `json:"environment_id" binding:"required"`
		DatabaseName  string `json:"database_name" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("ERROR: Failed to bind request JSON: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	log.Printf("DEBUG: Creating deployment - MigrationID: %s, EnvironmentID: %s, DatabaseName: %s", migrationID, req.EnvironmentID, req.DatabaseName)

	// Get databases in the target environment to find matching database
	databases, err := h.db.GetDatabasesByEnvironment(c.Request.Context(), req.EnvironmentID)
	if err != nil {
		log.Printf("ERROR: Failed to get databases for environment %s: %v", req.EnvironmentID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get databases for environment"})
		return
	}

	// Find database with matching name
	var targetDatabase *models.Database
	for _, db := range databases {
		if db.Name == req.DatabaseName {
			targetDatabase = &db
			break
		}
	}

	if targetDatabase == nil {
		log.Printf("ERROR: Database '%s' not found in environment %s", req.DatabaseName, req.EnvironmentID)
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Database '%s' not found in target environment", req.DatabaseName)})
		return
	}

	log.Printf("DEBUG: Found matching database %s (ID: %s) in environment %s", req.DatabaseName, targetDatabase.ID, req.EnvironmentID)
	deployments, err := h.db.GetMigrationDeployments(c.Request.Context(), migrationID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Check if deployment for this environment-database combination already exists
	for _, dep := range deployments {
		if dep.EnvironmentID.String() == req.EnvironmentID &&
			(dep.DatabaseID != nil && dep.DatabaseID.String() == targetDatabase.ID.String()) {
			log.Printf("SECURITY: Existing deployment found for migration %s, environment %s, database %s - status: %s", migrationID, req.EnvironmentID, req.DatabaseName, dep.Status)
			// If deployment exists but is not applied, return it. If applied, don't allow recreation.
			if dep.Status == models.StatusApplied {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Migration already applied to this database"})
				return
			}
			// Return existing deployment for pending/approved/rejected states
			c.JSON(http.StatusOK, dep)
			return
		}
	}

	// Parse UUIDs with proper error handling
	migrationUUID, err := uuid.Parse(migrationID)
	if err != nil {
		log.Printf("ERROR: Invalid migration ID UUID: %s, error: %v", migrationID, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid migration ID format"})
		return
	}

	environmentUUID, err := uuid.Parse(req.EnvironmentID)
	if err != nil {
		log.Printf("ERROR: Invalid environment ID UUID: %s, error: %v", req.EnvironmentID, err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid environment ID format"})
		return
	}

	deployment := &models.MigrationDeployment{
		MigrationID:   migrationUUID,
		EnvironmentID: environmentUUID,
		DatabaseID:    uuidPtr(targetDatabase.ID),
		Status:        models.StatusPending,
	}

	log.Printf("SECURITY: Creating new deployment for migration %s, environment %s, database %s (ID: %s) with status: %s", migrationID, req.EnvironmentID, req.DatabaseName, targetDatabase.ID, deployment.Status)

	if err := h.db.CreateMigrationDeployment(c.Request.Context(), deployment); err != nil {
		log.Printf("ERROR: Failed to create deployment for migration %s: %v", migrationID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	log.Printf("SECURITY: Deployment created successfully: %s with status: %s", deployment.ID, deployment.Status)
	c.JSON(http.StatusCreated, deployment)
}

func uuidPtr(u uuid.UUID) *uuid.UUID {
	return &u
}
