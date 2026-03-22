package handlers

import (
	"context"
	"net/http"

	"db-flow-backend/internal/licensing"
	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type EnvironmentHandler struct {
	db             EnvironmentDatabase
	licenseService *licensing.LicenseService
}

type EnvironmentDatabase interface {
	GetEnvironments(ctx context.Context) ([]models.Environment, error)
	GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error)
	CreateEnvironment(ctx context.Context, env *models.Environment) error
	CountEnvironments(ctx context.Context) (int, error)
}

func NewEnvironmentHandler(db EnvironmentDatabase, ls *licensing.LicenseService) *EnvironmentHandler {
	return &EnvironmentHandler{db: db, licenseService: ls}
}

// GetEnvironments godoc
// @Summary Get all environments
// @Description Retrieve all environments with their database configurations
// @Tags environments
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {array} models.Environment
// @Failure 500 {object} map[string]string
// @Router /environments [get]
func (h *EnvironmentHandler) GetEnvironments(c *gin.Context) {
	environments, err := h.db.GetEnvironments(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, environments)
}

// GetEnvironment godoc
// @Summary Get environment by ID
// @Description Retrieve a specific environment by its ID
// @Tags environments
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Environment ID"
// @Success 200 {object} models.EnvironmentWithDatabases
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments/{id} [get]
func (h *EnvironmentHandler) GetEnvironment(c *gin.Context) {
	id := c.Param("id")

	environment, err := h.db.GetEnvironmentByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Environment not found"})
		return
	}

	c.JSON(http.StatusOK, environment)
}

type CreateEnvironmentRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	Color       string `json:"color"`
}

// CreateEnvironment godoc
// @Summary Create a new environment
// @Description Create a new deployment environment
// @Tags environments
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param environment body models.Environment true "Environment object"
// @Success 201 {object} models.Environment
// @Failure 400 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /environments [post]
func (h *EnvironmentHandler) CreateEnvironment(c *gin.Context) {
	var req CreateEnvironmentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	// Check environment limit against current plan
	if h.licenseService != nil {
		count, err := h.db.CountEnvironments(c.Request.Context())
		if err == nil {
			if limitErr := h.licenseService.CheckEnvironmentLimit(c.Request.Context(), count); limitErr != nil {
				c.JSON(http.StatusForbidden, gin.H{
					"error":            limitErr.Error(),
					"upgrade_required": true,
					"required_plan":    "PRO",
				})
				return
			}
		}
	}

	if req.Color == "" {
		req.Color = "#3b82f6"
	}

	environment := &models.Environment{
		Name:        req.Name,
		Description: &req.Description,
		Color:       req.Color,
		CreatedBy:   uuidPtr(uuid.MustParse(userID.(string))),
	}

	if err := h.db.CreateEnvironment(c.Request.Context(), environment); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, environment)
}
