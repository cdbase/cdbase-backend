package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type SQLValidationDatabase interface {
	GetSQLValidationRuleGroupsWithRules(ctx context.Context, databaseType *string) ([]models.SQLValidationRuleGroupWithRules, error)
	UpdateSQLValidationRuleGroupPartial(ctx context.Context, id uuid.UUID, name *string, enabled *bool, sortOrder *int) error
	UpdateSQLValidationRulePartial(ctx context.Context, id uuid.UUID, enabled *bool, ruleType *string, config json.RawMessage, message *string) error
}

type SQLValidationHandler struct {
	db SQLValidationDatabase
}

func NewSQLValidationHandler(db SQLValidationDatabase) *SQLValidationHandler {
	return &SQLValidationHandler{db: db}
}

// GetSQLReviewCatalog returns the full built-in catalog of review rules
// with their default category, severity, and description.
// The frontend uses this to render the SQL validation admin UI.
func (h *SQLValidationHandler) GetSQLReviewCatalog(c *gin.Context) {
	engine := c.Query("engine")
	c.JSON(http.StatusOK, GetBuiltinCatalogForEngine(engine))
}

func (h *SQLValidationHandler) GetSQLValidationRules(c *gin.Context) {
	dbType := c.Query("database_type")
	var dbTypePtr *string
	if strings.TrimSpace(dbType) != "" {
		dbTypePtr = &dbType
	}

	groups, err := h.db.GetSQLValidationRuleGroupsWithRules(c.Request.Context(), dbTypePtr)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load SQL validation rules"})
		return
	}

	c.JSON(http.StatusOK, groups)
}

type updateSQLValidationGroupRequest struct {
	Name      *string `json:"name"`
	Enabled   *bool   `json:"enabled"`
	SortOrder *int    `json:"sort_order"`
}

func (h *SQLValidationHandler) UpdateSQLValidationGroup(c *gin.Context) {
	groupIDStr := c.Param("id")
	groupID, err := uuid.Parse(groupIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid group ID"})
		return
	}

	var req updateSQLValidationGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.db.UpdateSQLValidationRuleGroupPartial(c.Request.Context(), groupID, req.Name, req.Enabled, req.SortOrder); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update group"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"id": groupID})
}

type updateSQLValidationRuleRequest struct {
	Enabled  *bool           `json:"enabled"`
	RuleType *string         `json:"rule_type"`
	Config   json.RawMessage `json:"config"`
	Message  *string         `json:"message"`
}

func (h *SQLValidationHandler) UpdateSQLValidationRule(c *gin.Context) {
	ruleIDStr := c.Param("id")
	ruleID, err := uuid.Parse(ruleIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid rule ID"})
		return
	}

	var req updateSQLValidationRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.db.UpdateSQLValidationRulePartial(c.Request.Context(), ruleID, req.Enabled, req.RuleType, req.Config, req.Message); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update rule"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"id": ruleID})
}
