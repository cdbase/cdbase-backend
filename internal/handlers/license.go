package handlers

import (
	"net/http"

	"db-flow-backend/internal/licensing"
	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LicenseHandler handles license and branding API endpoints.
type LicenseHandler struct {
	pool           *pgxpool.Pool
	licenseService *licensing.LicenseService
}

// NewLicenseHandler creates a new LicenseHandler.
func NewLicenseHandler(pool *pgxpool.Pool, licenseService *licensing.LicenseService) *LicenseHandler {
	return &LicenseHandler{
		pool:           pool,
		licenseService: licenseService,
	}
}

// GetLicenseStatus returns the current license/subscription status.
// @Summary Get license status
// @Description Returns the current plan, features, limits, and usage
// @Tags license
// @Security BearerAuth
// @Produce json
// @Success 200 {object} licensing.LicenseStatusResponse
// @Router /license/status [get]
func (h *LicenseHandler) GetLicenseStatus(c *gin.Context) {
	status, err := h.licenseService.GetLicenseStatus(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get license status"})
		return
	}
	c.JSON(http.StatusOK, status)
}

// ActivateLicense activates a license key.
// @Summary Activate license
// @Description Upload and activate a license key (admin only)
// @Tags license
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param body body activateLicenseRequest true "License key"
// @Success 200 {object} licensing.Subscription
// @Failure 400 {object} map[string]string
// @Router /admin/license [post]
func (h *LicenseHandler) ActivateLicense(c *gin.Context) {
	var req activateLicenseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	if req.LicenseKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "License key is required"})
		return
	}

	sub, err := h.licenseService.StoreLicense(c.Request.Context(), req.LicenseKey)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":    "License activated successfully",
		"plan":       sub.Plan,
		"org_name":   sub.OrgName,
		"expires_at": sub.ExpiresAt,
		"trialing":   sub.Trialing,
		"features":   sub.Features,
	})
}

// RemoveLicense deactivates the current license.
// @Summary Remove license
// @Description Deactivate the current license (admin only)
// @Tags license
// @Security BearerAuth
// @Produce json
// @Success 200 {object} map[string]string
// @Router /admin/license [delete]
func (h *LicenseHandler) RemoveLicense(c *gin.Context) {
	if err := h.licenseService.RemoveLicense(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove license"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "License removed successfully"})
}

// GetFeatures returns the list of available features for the current plan.
// @Summary Get available features
// @Description Returns the list of features available under the current license plan
// @Tags license
// @Security BearerAuth
// @Produce json
// @Success 200 {array} string
// @Router /license/features [get]
func (h *LicenseHandler) GetFeatures(c *gin.Context) {
	sub := h.licenseService.LoadSubscription(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{
		"plan":     sub.Plan,
		"features": sub.Features,
	})
}

// GetBrandingSettings returns the current branding settings.
// @Summary Get branding settings
// @Description Returns custom branding settings (enterprise only)
// @Tags license
// @Security BearerAuth
// @Produce json
// @Success 200 {object} models.BrandingSettings
// @Router /admin/branding [get]
func (h *LicenseHandler) GetBrandingSettings(c *gin.Context) {
	var settings models.BrandingSettings
	err := h.pool.QueryRow(c.Request.Context(),
		`SELECT id, logo_url, app_name, primary_color, favicon_url, created_at, updated_at
		 FROM branding_settings ORDER BY created_at LIMIT 1`,
	).Scan(
		&settings.ID,
		&settings.LogoURL,
		&settings.AppName,
		&settings.PrimaryColor,
		&settings.FaviconURL,
		&settings.CreatedAt,
		&settings.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusOK, models.BrandingSettings{
				AppName:      "DB Flow",
				PrimaryColor: "#3b82f6",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get branding settings"})
		return
	}
	c.JSON(http.StatusOK, settings)
}

// UpdateBrandingSettings updates the branding settings.
// @Summary Update branding settings
// @Description Update custom branding settings (enterprise only)
// @Tags license
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param body body updateBrandingRequest true "Branding settings"
// @Success 200 {object} models.BrandingSettings
// @Router /admin/branding [put]
func (h *LicenseHandler) UpdateBrandingSettings(c *gin.Context) {
	var req updateBrandingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	var settings models.BrandingSettings
	err := h.pool.QueryRow(c.Request.Context(),
		`UPDATE branding_settings SET
			logo_url = COALESCE($1, logo_url),
			app_name = COALESCE($2, app_name),
			primary_color = COALESCE($3, primary_color),
			favicon_url = COALESCE($4, favicon_url),
			updated_at = NOW()
		 WHERE id = (SELECT id FROM branding_settings ORDER BY created_at LIMIT 1)
		 RETURNING id, logo_url, app_name, primary_color, favicon_url, created_at, updated_at`,
		req.LogoURL,
		req.AppName,
		req.PrimaryColor,
		req.FaviconURL,
	).Scan(
		&settings.ID,
		&settings.LogoURL,
		&settings.AppName,
		&settings.PrimaryColor,
		&settings.FaviconURL,
		&settings.CreatedAt,
		&settings.UpdatedAt,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update branding settings"})
		return
	}

	c.JSON(http.StatusOK, settings)
}

type activateLicenseRequest struct {
	LicenseKey string `json:"license_key" binding:"required"`
}

type updateBrandingRequest struct {
	LogoURL      *string `json:"logo_url"`
	AppName      *string `json:"app_name"`
	PrimaryColor *string `json:"primary_color"`
	FaviconURL   *string `json:"favicon_url"`
}
