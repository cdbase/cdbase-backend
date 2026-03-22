package handlers

import (
	"context"
	"net/http"
	"strings"

	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type SlackSettingsDatabase interface {
	GetSlackSettings(ctx context.Context) (*models.SlackSettings, error)
	CreateSlackSettings(ctx context.Context, settings *models.SlackSettings) error
	UpdateSlackSettings(ctx context.Context, settings *models.SlackSettings) error
}

type SlackSettingsHandler struct {
	db SlackSettingsDatabase
}

func NewSlackSettingsHandler(db SlackSettingsDatabase) *SlackSettingsHandler {
	return &SlackSettingsHandler{
		db: db,
	}
}

// validateWebhookURL performs basic validation of Slack webhook URL
func validateWebhookURL(url string) bool {
	if url == "" {
		return true // Empty URL is allowed (notifications disabled)
	}

	// Basic validation: should start with https://hooks.slack.com/
	return strings.HasPrefix(url, "https://hooks.slack.com/") && len(url) > 30
}

// GetSlackSettings godoc
// @Summary Get Slack notification settings
// @Description Retrieve current Slack notification configuration
// @Tags slack
// @Produce json
// @Security BearerAuth
// @Success 200 {object} models.SlackSettings
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /admin/slack/settings [get]
func (h *SlackSettingsHandler) GetSlackSettings(c *gin.Context) {
	settings, err := h.db.GetSlackSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Slack settings not found"})
		return
	}

	c.JSON(http.StatusOK, settings)
}

// CreateSlackSettings godoc
// @Summary Create Slack notification settings
// @Description Create new Slack notification configuration
// @Tags slack
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param settings body models.SlackSettings true "Slack settings"
// @Success 201 {object} models.SlackSettings
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /admin/slack/settings [post]
func (h *SlackSettingsHandler) CreateSlackSettings(c *gin.Context) {
	var settings models.SlackSettings
	if err := c.ShouldBindJSON(&settings); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate webhook URL
	if settings.WebhookURL != nil && !validateWebhookURL(*settings.WebhookURL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Slack webhook URL. Must be a valid Slack webhook URL starting with https://hooks.slack.com/"})
		return
	}

	// Set default notification types if not provided
	if settings.NotificationTypes == nil {
		defaultTypes := `["create_migration", "approve_migration", "apply_migration", "fail_migration"]`
		settings.NotificationTypes = &defaultTypes
	}

	if err := h.db.CreateSlackSettings(c.Request.Context(), &settings); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, settings)
}

// UpdateSlackSettings godoc
// @Summary Update Slack notification settings
// @Description Update existing Slack notification configuration
// @Tags slack
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param settings body models.SlackSettings true "Slack settings"
// @Success 200 {object} models.SlackSettings
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /admin/slack/settings [put]
func (h *SlackSettingsHandler) UpdateSlackSettings(c *gin.Context) {
	var settings models.SlackSettings
	if err := c.ShouldBindJSON(&settings); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate webhook URL
	if settings.WebhookURL != nil && !validateWebhookURL(*settings.WebhookURL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Slack webhook URL. Must be a valid Slack webhook URL starting with https://hooks.slack.com/"})
		return
	}

	// Get existing settings to ensure we have an ID
	existingSettings, err := h.db.GetSlackSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Slack settings not found"})
		return
	}

	// Use existing ID
	settings.ID = existingSettings.ID

	if err := h.db.UpdateSlackSettings(c.Request.Context(), &settings); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, settings)
}

// UpsertSlackSettings godoc
// @Summary Create or update Slack notification settings
// @Description Create new settings or update existing ones
// @Tags slack
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param settings body models.SlackSettings true "Slack settings"
// @Success 200 {object} models.SlackSettings
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /admin/slack/settings [put]
func (h *SlackSettingsHandler) UpsertSlackSettings(c *gin.Context) {
	var settings models.SlackSettings
	if err := c.ShouldBindJSON(&settings); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Set default notification types if not provided
	if settings.NotificationTypes == nil {
		defaultTypes := `["create_migration", "approve_migration", "apply_migration", "fail_migration"]`
		settings.NotificationTypes = &defaultTypes
	}

	// Try to get existing settings first
	existingSettings, err := h.db.GetSlackSettings(c.Request.Context())
	if err != nil {
		// No existing settings, create new ones
		settings.ID = uuid.New()
		if err := h.db.CreateSlackSettings(c.Request.Context(), &settings); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	} else {
		// Update existing settings
		settings.ID = existingSettings.ID
		if err := h.db.UpdateSlackSettings(c.Request.Context(), &settings); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, settings)
}
