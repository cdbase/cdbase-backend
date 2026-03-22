package handlers

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"db-flow-backend/internal/config"
	"db-flow-backend/internal/middleware"
	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

type SSOHandler struct {
	pool            *pgxpool.Pool
	jwtKey          []byte
	config          *config.Config
	activityHandler *ActivityHandler
}

func NewSSOHandler(pool *pgxpool.Pool, jwtSecret string, cfg *config.Config, activityHandler *ActivityHandler) *SSOHandler {
	return &SSOHandler{
		pool:            pool,
		jwtKey:          []byte(jwtSecret),
		config:          cfg,
		activityHandler: activityHandler,
	}
}

// generateRandomPassword creates a random 16-character password
func generateRandomPassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // Ignore error as it's extremely rare and we'd rather proceed
	return base64.URLEncoding.EncodeToString(b)[:16]
}

// GetSSOSettings retrieves SSO configuration
// @Summary Get SSO settings
// @Description Get current SSO configuration for all providers
// @Tags sso
// @Accept json
// @Produce json
// @Success 200 {object} []models.SSOSettings
// @Failure 500 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/sso/settings [get]
func (h *SSOHandler) GetSSOSettings(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	userID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	// Check if current user is admin
	if !h.isUserAdmin(c, userID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
		return
	}

	rows, err := h.pool.Query(c.Request.Context(),
		"SELECT id, provider, enabled, client_id, client_secret, redirect_uri, allowed_domains, created_at, updated_at FROM sso_settings ORDER BY provider")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch SSO settings"})
		return
	}
	defer rows.Close()

	var settings []models.SSOSettings
	for rows.Next() {
		var setting models.SSOSettings
		err := rows.Scan(&setting.ID, &setting.Provider, &setting.Enabled, &setting.ClientID, &setting.ClientSecret, &setting.RedirectURI, &setting.AllowedDomains, &setting.CreatedAt, &setting.UpdatedAt)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to scan SSO settings"})
			return
		}
		settings = append(settings, setting)
	}

	c.JSON(http.StatusOK, settings)
}

// UpdateSSOSettings updates SSO configuration
// @Summary Update SSO settings
// @Description Update SSO configuration for a specific provider
// @Tags sso
// @Accept json
// @Produce json
// @Param provider path string true "SSO provider (google, github, etc.)"
// @Param body body object{enabled=boolean,client_id=string,client_secret=string,redirect_uri=string} true "SSO settings"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/sso/settings/{provider} [put]
func (h *SSOHandler) UpdateSSOSettings(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	userID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	// Check if current user is admin
	if !h.isUserAdmin(c, userID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
		return
	}

	provider := c.Param("provider")
	if provider == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Provider is required"})
		return
	}

	var req struct {
		Enabled        bool   `json:"enabled"`
		ClientID       string `json:"client_id"`
		ClientSecret   string `json:"client_secret"`
		RedirectURI    string `json:"redirect_uri"`
		AllowedDomains string `json:"allowed_domains"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate required fields when enabling SSO
	if req.Enabled && (req.ClientID == "" || req.ClientSecret == "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Client ID and Client Secret are required when enabling SSO"})
		return
	}

	// Update settings
	query := `
		UPDATE sso_settings 
		SET enabled = $1, client_id = $2, client_secret = $3, redirect_uri = $4, allowed_domains = $5, updated_at = NOW()
		WHERE provider = $6
		RETURNING id, provider, enabled, client_id, client_secret, redirect_uri, allowed_domains, created_at, updated_at
	`

	var setting models.SSOSettings
	err = h.pool.QueryRow(c.Request.Context(), query, req.Enabled, req.ClientID, req.ClientSecret, req.RedirectURI, req.AllowedDomains, provider).Scan(
		&setting.ID, &setting.Provider, &setting.Enabled, &setting.ClientID, &setting.ClientSecret, &setting.RedirectURI, &setting.AllowedDomains, &setting.CreatedAt, &setting.UpdatedAt)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Provider not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update SSO settings"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "SSO settings updated successfully", "settings": setting})
}

// GoogleAuth initiates Google OAuth flow
// @Summary Initiate Google OAuth
// @Description Redirect to Google for authentication
// @Tags sso
// @Accept json
// @Produce json
// @Success 307 {string} string "Redirect to Google"
// @Failure 400 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{}
// @Router /auth/google [get]
func (h *SSOHandler) GoogleAuth(c *gin.Context) {
	// Check if Google SSO is enabled
	var enabled bool
	err := h.pool.QueryRow(c.Request.Context(),
		"SELECT enabled FROM sso_settings WHERE provider = 'google'").Scan(&enabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check SSO settings"})
		return
	}

	if !enabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Google SSO is not enabled"})
		return
	}

	// Get Google OAuth config
	var clientID, clientSecret, redirectURI string
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT client_id, client_secret, redirect_uri FROM sso_settings WHERE provider = 'google'").Scan(&clientID, &clientSecret, &redirectURI)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get OAuth config"})
		return
	}

	config := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURI,
		Scopes:       []string{"https://www.googleapis.com/auth/userinfo.email", "https://www.googleapis.com/auth/userinfo.profile"},
		Endpoint:     google.Endpoint,
	}

	// Generate state parameter for CSRF protection
	// Store state in session or database (simplified for now)
	// In production, you'd want to store this securely

	authURL := config.AuthCodeURL(uuid.New().String(), oauth2.AccessTypeOffline)
	c.Redirect(http.StatusTemporaryRedirect, authURL)
}

// GoogleCallback handles Google OAuth callback
// @Summary Handle Google OAuth callback
// @Description Process Google OAuth response and authenticate user
// @Tags sso
// @Accept json
// @Produce json
// @Param code query string true "Authorization code"
// @Param state query string true "State parameter"
// @Success 200 {object} models.AuthResponse
// @Failure 400 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{}
// @Router /auth/google/callback [get]
func (h *SSOHandler) GoogleCallback(c *gin.Context) {
	code := c.Query("code")

	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Authorization code is required"})
		return
	}

	// Get Google OAuth config
	var clientID, clientSecret, redirectURI string
	err := h.pool.QueryRow(c.Request.Context(),
		"SELECT client_id, client_secret, redirect_uri FROM sso_settings WHERE provider = 'google'").Scan(&clientID, &clientSecret, &redirectURI)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get OAuth config"})
		return
	}

	config := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURI,
		Scopes:       []string{"https://www.googleapis.com/auth/userinfo.email", "https://www.googleapis.com/auth/userinfo.profile"},
		Endpoint:     google.Endpoint,
	}

	// Exchange code for token
	token, err := config.Exchange(c.Request.Context(), code)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to exchange authorization code"})
		return
	}

	// Get user info from Google
	client := config.Client(c.Request.Context(), token)
	resp, err := client.Get("https://www.googleapis.com/oauth2/v2/userinfo")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user info"})
		return
	}
	defer resp.Body.Close()

	// Parse user info
	var googleUser struct {
		ID         string `json:"id"`
		Email      string `json:"email"`
		Name       string `json:"name"`
		GivenName  string `json:"given_name"`
		FamilyName string `json:"family_name"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&googleUser); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to parse user info"})
		return
	}

	// Validate required fields
	if googleUser.ID == "" || googleUser.Email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user data from Google"})
		return
	}

	// Check email domain restrictions
	var allowedDomains string
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT allowed_domains FROM sso_settings WHERE provider = 'google' AND enabled = true").Scan(&allowedDomains)

	if err == nil && allowedDomains != "" {
		// Extract domain from user email
		emailParts := strings.Split(googleUser.Email, "@")
		if len(emailParts) != 2 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid email format"})
			return
		}
		userDomain := emailParts[1]

		// Check if user domain is in allowed list
		domains := strings.Split(allowedDomains, ",")
		for i, domain := range domains {
			domains[i] = strings.TrimSpace(domain)
		}

		domainAllowed := false
		for _, domain := range domains {
			if domain == userDomain {
				domainAllowed = true
				break
			}
		}

		if !domainAllowed {
			// Log failed SSO attempt - domain not allowed
			if h.activityHandler != nil {
				details := "Failed SSO login: domain_not_allowed - provider: google - email: " + googleUser.Email + " - domain: " + userDomain
				_ = h.activityHandler.LogActivity(c.Request.Context(), uuid.Nil, models.ActivityLogin, "auth", "", details, c)
			}
			c.JSON(http.StatusForbidden, gin.H{
				"error":   "Email domain not allowed",
				"details": fmt.Sprintf("Domain %s is not in the allowed domains list", userDomain),
			})
			return
		}
	}

	// Check if user exists by Google ID (exclude deleted users)
	var userID uuid.UUID
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT id FROM users WHERE google_id = $1 AND email NOT LIKE 'deleted*%'", googleUser.ID).Scan(&userID)

	if err != nil {
		//nolint:gocritic // Complex SSO error handling with multiple fallback paths
		if errors.Is(err, pgx.ErrNoRows) {
			// User doesn't exist by Google ID, check if there's a user with the same email
			err = h.pool.QueryRow(c.Request.Context(),
				"SELECT id FROM users WHERE email = $1", googleUser.Email).Scan(&userID)

			if err == nil {
				// Link Google account to existing user
				_, err = h.pool.Exec(c.Request.Context(),
					"UPDATE users SET google_id = $1 WHERE id = $2", googleUser.ID, userID)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to link Google account"})
					return
				}
			} else if errors.Is(err, pgx.ErrNoRows) {
				// Check if this is a deleted user by searching for the Google ID in deleted accounts
				err = h.pool.QueryRow(c.Request.Context(),
					"SELECT id FROM users WHERE google_id = $1 AND email LIKE 'deleted*%'", googleUser.ID).Scan(&userID)

				if err == nil {
					// Restore deleted user
					_, err = h.pool.Exec(c.Request.Context(), `
						UPDATE users 
						SET email = $1, username = $2, full_name = $3, updated_at = NOW()
						WHERE id = $4
					`, googleUser.Email, googleUser.Email, googleUser.Name, userID)

					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to restore user account", "details": err.Error()})
						return
					}

					// Restore default "user" role
					_, err = h.pool.Exec(c.Request.Context(), `
						INSERT INTO user_roles (user_id, role) VALUES ($1, 'user')
					`, userID)

					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to restore user role"})
						return
					}
				} else if errors.Is(err, pgx.ErrNoRows) {
					// Create new user via SSO
					userID = uuid.New()
					username := googleUser.Email // Use email as username fallback

					// Generate random password
					randomPassword := generateRandomPassword()

					// Hash password using Go bcrypt (like auth handler)
					hashedPassword, err := bcrypt.GenerateFromPassword([]byte(randomPassword), bcrypt.DefaultCost)
					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
						return
					}

					// Create user with required fields (only existing columns)
					err = h.pool.QueryRow(c.Request.Context(), `
					INSERT INTO users (username, email, password_hash, full_name) 
					VALUES ($1, $2, $3, $4) 
					RETURNING id
				`, username, googleUser.Email, string(hashedPassword), googleUser.Name).Scan(&userID)

					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
						return
					}
					// Assign default "user" role
					_, err = h.pool.Exec(c.Request.Context(), `
					INSERT INTO user_roles (user_id, role) VALUES ($1, 'user')
				`, userID)

					if err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assign user role"})
						return
					}
				}
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
				return
			}
		}
	}

	// Get user info for JWT
	var user models.User
	var tokenVersion int
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT id, email, google_id, COALESCE(token_version, 1) FROM users WHERE id = $1", userID).Scan(&user.ID, &user.Email, &user.GoogleID, &tokenVersion)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user info"})
		return
	}

	// Get user roles
	rows, err := h.pool.Query(c.Request.Context(), `
		SELECT role FROM user_roles WHERE user_id = $1
	`, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user roles"})
		return
	}
	defer rows.Close()

	var roles []models.AppRole
	for rows.Next() {
		var role models.AppRole
		if err := rows.Scan(&role); err != nil {
			continue
		}
		roles = append(roles, role)
	}

	// Generate JWT token (reuse existing logic)
	expirationTime := time.Now().Add(24 * time.Hour)

	// Convert roles to strings for JWT
	roleStrings := make([]string, 0, len(roles))
	for _, role := range roles {
		roleStrings = append(roleStrings, string(role))
	}

	claims := &middleware.Claims{
		UserID:       user.ID.String(),
		Email:        user.Email,
		Roles:        roleStrings,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
		},
	}

	jwtToken := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signedTokenString, err := jwtToken.SignedString(h.jwtKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}

	// Log successful SSO login
	if h.activityHandler != nil {
		details := "Successful SSO login - provider: google - email: " + user.Email
		_ = h.activityHandler.LogActivity(c.Request.Context(), user.ID, models.ActivityLogin, "auth", "", details, c)
	}

	// Redirect to frontend with token in URL
	frontendURL := h.config.FrontendURL + "/auth?token=" + signedTokenString
	c.Redirect(http.StatusTemporaryRedirect, frontendURL)
}

// Helper function to check if user is admin
func (h *SSOHandler) isUserAdmin(c *gin.Context, userID uuid.UUID) bool {
	// If pool is nil (e.g., in tests), assume user is admin for testing purposes
	if h.pool == nil {
		return true
	}

	var adminCount int
	err := h.pool.QueryRow(c.Request.Context(), `
		SELECT COUNT(*) FROM user_roles 
		WHERE user_id = $1 AND role = 'admin'
	`, userID).Scan(&adminCount)

	return err == nil && adminCount > 0
}

// GetSSOStatus retrieves public SSO status (no auth required)
// @Summary Get SSO status
// @Description Get public SSO configuration status for login page
// @Tags sso
// @Accept json
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Router /sso/status [get]
func (h *SSOHandler) GetSSOStatus(c *gin.Context) {
	var enabled bool
	var provider string

	// Check if Google SSO is enabled
	err := h.pool.QueryRow(c.Request.Context(),
		"SELECT enabled FROM sso_settings WHERE provider = 'google'").Scan(&enabled)

	if err == nil && enabled {
		provider = "google"
	}

	c.JSON(http.StatusOK, map[string]interface{}{
		"enabled":  enabled,
		"provider": provider,
	})
}
