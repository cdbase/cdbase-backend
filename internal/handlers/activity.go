package handlers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ActivityDatabase interface for activity operations
type ActivityDatabase interface {
	CreateActivity(ctx context.Context, activity *models.Activity) error
	GetActivities(ctx context.Context, limit int, offset int) ([]models.ActivityWithUser, error)
}

// ActivityHandler handles activity-related requests
type ActivityHandler struct {
	db ActivityDatabase
}

// NewActivityHandler creates a new activity handler
func NewActivityHandler(db ActivityDatabase) *ActivityHandler {
	return &ActivityHandler{db: db}
}

// LogActivity helper function to create activity logs
func (h *ActivityHandler) LogActivity(ctx context.Context, userID uuid.UUID, actionType models.ActivityType, resourceType, resourceID, details string, c *gin.Context) error {
	clientIP := c.ClientIP()
	userAgent := c.GetHeader("User-Agent")

	activity := &models.Activity{
		ID:           uuid.New(),
		UserID:       userID,
		ActionType:   actionType,
		ResourceType: resourceType,
		ResourceID:   &resourceID,
		Details:      &details,
		IPAddress:    &clientIP,
		UserAgent:    &userAgent,
		CreatedAt:    time.Now(),
	}

	return h.db.CreateActivity(ctx, activity)
}

// GetActivities godoc
// @Summary Get activity log
// @Description Get paginated list of all activities
// @Tags activities
// @Produce json
// @Security BearerAuth
// @Param page query int false "Page number" default(1)
// @Param limit query int false "Items per page" default(20)
// @Success 200 {array} models.ActivityWithUser
// @Failure 500 {object} map[string]string
// @Router /activities [get]
func (h *ActivityHandler) GetActivities(c *gin.Context) {
	// Parse pagination parameters
	pageStr := c.DefaultQuery("page", "1")
	limitStr := c.DefaultQuery("limit", "20")

	page, err := strconv.Atoi(pageStr)
	if err != nil || page < 1 {
		page = 1
	}

	limit, err := strconv.Atoi(limitStr)
	if err != nil || limit < 1 || limit > 100 {
		limit = 20
	}

	offset := (page - 1) * limit

	activities, err := h.db.GetActivities(c.Request.Context(), limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, activities)
}
