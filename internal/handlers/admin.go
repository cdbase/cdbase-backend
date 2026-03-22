package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"db-flow-backend/internal/licensing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type AdminHandler struct {
	pool           *pgxpool.Pool
	licenseService *licensing.LicenseService
}

func NewAdminHandler(pool *pgxpool.Pool, ls *licensing.LicenseService) *AdminHandler {
	return &AdminHandler{pool: pool, licenseService: ls}
}

// PromoteUserToAdmin promotes a user to admin role
// @Summary Promote user to admin
// @Description Promote a user to admin role. Only existing admins can use this.
// @Tags admin
// @Accept json
// @Produce json
// @Param email path string true "User email to promote"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/promote/{email} [post]
func (h *AdminHandler) PromoteUserToAdmin(c *gin.Context) {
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
		c.JSON(http.StatusForbidden, gin.H{"error": "Only admins can promote users"})
		return
	}

	targetEmail := c.Param("email")
	if targetEmail == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Target email is required"})
		return
	}

	// Get target user ID from users table (local PostgreSQL)
	var targetUserID uuid.UUID
	err = h.pool.QueryRow(c.Request.Context(), `
		SELECT id FROM users 
		WHERE email = $1
	`, targetEmail).Scan(&targetUserID)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found or not confirmed"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	// Check if user already has admin role
	var existingRole string
	err = h.pool.QueryRow(c.Request.Context(), `
		SELECT role FROM user_roles 
		WHERE user_id = $1 AND role = 'admin'
	`, targetUserID).Scan(&existingRole)

	if err == nil {
		c.JSON(http.StatusOK, gin.H{"message": "User already has admin role"})
		return
	}

	// Insert admin role
	_, err = h.pool.Exec(c.Request.Context(), `
		INSERT INTO user_roles (user_id, role) VALUES ($1, 'admin')
	`, targetUserID)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to promote user"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "User promoted to admin successfully"})
}

// CreateFirstAdmin creates the first admin user (bypasses RLS)
// @Summary Create first admin
// @Description Creates the first admin user. Only works if no admins exist.
// @Tags admin
// @Accept json
// @Produce json
// @Param email path string true "User email to make admin"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{}
// @Failure 409 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/first/{email} [post]
func (h *AdminHandler) CreateFirstAdmin(c *gin.Context) {
	targetEmail := c.Param("email")
	if targetEmail == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Target email is required"})
		return
	}

	// Check if any admins already exist
	var adminCount int
	err := h.pool.QueryRow(c.Request.Context(), `
		SELECT COUNT(*) FROM user_roles WHERE role = 'admin'
	`).Scan(&adminCount)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	if adminCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Admins already exist"})
		return
	}

	// Get target user ID from users table (local PostgreSQL)
	var targetUserID uuid.UUID
	err = h.pool.QueryRow(c.Request.Context(), `
		SELECT id FROM users 
		WHERE email = $1
	`, targetEmail).Scan(&targetUserID)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found or not confirmed"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	// Use the security definer function to create first admin
	_, err = h.pool.Exec(c.Request.Context(), `
		SELECT create_first_admin($1)
	`, targetEmail)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create first admin"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "First admin created successfully"})
}

// GetUsers returns all users with their roles
// @Summary Get all users
// @Description Get list of all users with their roles
// @Tags admin
// @Accept json
// @Produce json
// @Success 200 {array} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/users [get]
func (h *AdminHandler) GetUsers(c *gin.Context) {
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
		c.JSON(http.StatusForbidden, gin.H{"error": "Only admins can view users"})
		return
	}

	// Get all users with their roles and SSO status
	rows, err := h.pool.Query(c.Request.Context(), `
		SELECT u.id, u.username, u.email, u.full_name, u.created_at, 
		       COALESCE(ur.roles, '{}') as roles,
		       CASE 
		         WHEN sso.provider IS NOT NULL THEN sso.provider
		         WHEN u.google_id IS NOT NULL THEN 'google'
		         ELSE 'password'
		       END as auth_type,
		       CASE 
		         WHEN sso.provider IS NOT NULL THEN sso.provider
		         WHEN u.google_id IS NOT NULL THEN 'google'
		         ELSE NULL
		       END as sso_provider
		FROM users u
		LEFT JOIN (
			SELECT user_id, ARRAY_AGG(role) as roles
			FROM user_roles
			GROUP BY user_id
		) ur ON u.id = ur.user_id
		LEFT JOIN user_sso_accounts sso ON u.id = sso.user_id
		ORDER BY u.created_at DESC
	`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	defer rows.Close()

	var users []map[string]interface{}
	for rows.Next() {
		var user struct {
			ID          uuid.UUID
			Username    string
			Email       string
			FullName    *string
			CreatedAt   time.Time
			Roles       []string
			AuthType    string
			SSOProvider *string
		}
		if err := rows.Scan(&user.ID, &user.Username, &user.Email, &user.FullName, &user.CreatedAt, &user.Roles, &user.AuthType, &user.SSOProvider); err != nil {
			continue
		}

		userMap := map[string]interface{}{
			"id":           user.ID,
			"username":     user.Username,
			"email":        user.Email,
			"full_name":    user.FullName,
			"created_at":   user.CreatedAt,
			"roles":        user.Roles,
			"auth_type":    user.AuthType,
			"sso_provider": user.SSOProvider,
		}
		users = append(users, userMap)
	}

	c.JSON(http.StatusOK, users)
}

// CreateUser creates a new user (admin only)
// @Summary Create new user
// @Description Create a new user account (admin only)
// @Tags admin
// @Accept json
// @Produce json
// @Param user body map[string]interface{} true "User creation data"
// @Success 201 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/users [post]
func (h *AdminHandler) CreateUser(c *gin.Context) {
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
		c.JSON(http.StatusForbidden, gin.H{"error": "Only admins can create users"})
		return
	}

	// Check seat limit
	if h.licenseService != nil {
		var userCount int
		if countErr := h.pool.QueryRow(c.Request.Context(), "SELECT COUNT(*) FROM users").Scan(&userCount); countErr == nil {
			if limitErr := h.licenseService.CheckSeatLimit(c.Request.Context(), userCount); limitErr != nil {
				c.JSON(http.StatusForbidden, gin.H{
					"error":            limitErr.Error(),
					"upgrade_required": true,
					"required_plan":    "PRO",
				})
				return
			}
		}
	}

	var req struct {
		Username string   `json:"username" binding:"required"`
		Email    string   `json:"email" binding:"required,email"`
		Password string   `json:"password" binding:"required,min=6"`
		FullName string   `json:"full_name"`
		Roles    []string `json:"roles"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Check if user already exists
	var existingEmail string
	err = h.pool.QueryRow(c.Request.Context(), "SELECT email FROM users WHERE email = $1", req.Email).Scan(&existingEmail)
	if err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "User with this email already exists"})
		return
	}

	// Hash password
	hashedPassword, err := h.hashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Create user
	var newUserID uuid.UUID
	err = h.pool.QueryRow(c.Request.Context(), `
		INSERT INTO users (username, email, password_hash, full_name) 
		VALUES ($1, $2, $3, $4) 
		RETURNING id
	`, req.Username, req.Email, hashedPassword, req.FullName).Scan(&newUserID)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	// Assign roles if provided
	if len(req.Roles) > 0 {
		for _, role := range req.Roles {
			_, err = h.pool.Exec(c.Request.Context(), `
				INSERT INTO user_roles (user_id, role) VALUES ($1, $2)
			`, newUserID, role)
			if err != nil {
				// Log error but continue
				_ = c.Error(err)
			}
		}
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "User created successfully",
		"user_id": newUserID,
	})
}

// UpdateUser updates user information (username, email, name, password, roles)
// @Summary Update user information
// @Description Update user details with conditional field updates
// @Tags admin
// @Accept json
// @Produce json
// @Param id path string true "User ID"
// @Param body body object{username=string,email=string,full_name=string,password=string,roles=[]string} true "User update data"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/users/{id} [put]
func (h *AdminHandler) UpdateUser(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	currentUserID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	// Check if current user is admin
	if !h.isUserAdmin(c, currentUserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
		return
	}

	targetUserID := c.Param("id")
	targetUserUUID, err := uuid.Parse(targetUserID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid target user ID"})
		return
	}

	// Prevent users from editing themselves (except password)
	if currentUserID == targetUserUUID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Cannot edit your own account through admin panel"})
		return
	}

	var req struct {
		Username *string   `json:"username"`
		Email    *string   `json:"email"`
		FullName *string   `json:"full_name"`
		Password *string   `json:"password"`
		Roles    *[]string `json:"roles"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Check if target user exists
	var existingUser struct {
		Email    string
		Username string
	}
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT email, username FROM users WHERE id = $1", targetUserUUID).Scan(&existingUser.Email, &existingUser.Username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		}
		return
	}

	// Build dynamic UPDATE query
	setParts := []string{}
	args := []interface{}{}
	argIndex := 1

	if req.Username != nil {
		// Check if username is already taken by another user
		var count int
		err := h.pool.QueryRow(c.Request.Context(),
			"SELECT COUNT(*) FROM users WHERE username = $1 AND id != $2", *req.Username, targetUserUUID).Scan(&count)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
			return
		}
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username already exists"})
			return
		}
		// Basic username validation
		if len(*req.Username) < 3 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username must be at least 3 characters"})
			return
		}
		if len(*req.Username) > 32 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username must be at most 32 characters"})
			return
		}
		// Alphanumeric validation (letters, numbers, underscore, hyphen)
		usernameRegex := `^[a-zA-Z0-9_-]+$`
		matched, _ := regexp.MatchString(usernameRegex, *req.Username)
		if !matched {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username can only contain letters, numbers, underscores, and hyphens"})
			return
		}
		setParts = append(setParts, "username = $"+strconv.Itoa(argIndex))
		args = append(args, *req.Username)
		argIndex++
	}

	if req.Email != nil {
		// Check if email is already taken by another user
		var count int
		err := h.pool.QueryRow(c.Request.Context(),
			"SELECT COUNT(*) FROM users WHERE email = $1 AND id != $2", *req.Email, targetUserUUID).Scan(&count)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
			return
		}
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Email already exists"})
			return
		}
		setParts = append(setParts, "email = $"+strconv.Itoa(argIndex))
		args = append(args, *req.Email)
		argIndex++
	}

	if req.FullName != nil {
		setParts = append(setParts, "full_name = $"+strconv.Itoa(argIndex))
		args = append(args, *req.FullName)
		argIndex++
	}

	if req.Password != nil && *req.Password != "" {
		// Check if user has SSO account - if so, prevent password change
		// Check both user_sso_accounts table and google_id column
		var ssoCount int
		err := h.pool.QueryRow(c.Request.Context(), `
			SELECT COUNT(*) FROM (
				SELECT 1 FROM user_sso_accounts WHERE user_id = $1
				UNION
				SELECT 1 FROM users WHERE id = $1 AND google_id IS NOT NULL
			) sso_users
		`, targetUserUUID).Scan(&ssoCount)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
			return
		}
		if ssoCount > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Cannot change password for SSO users"})
			return
		}

		hashedPassword, err := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
			return
		}
		setParts = append(setParts, "password_hash = $"+strconv.Itoa(argIndex))
		args = append(args, string(hashedPassword))
		argIndex++
	}

	// Update user basic info if there are fields to update
	if len(setParts) > 0 {
		query := "UPDATE users SET " + strings.Join(setParts, ", ") + " WHERE id = $" + strconv.Itoa(argIndex)
		args = append(args, targetUserUUID)

		_, err = h.pool.Exec(c.Request.Context(), query, args...)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user"})
			return
		}
	}

	// Update roles if provided
	if req.Roles != nil {
		// Check feature gate for moderator role
		if h.licenseService != nil {
			for _, role := range *req.Roles {
				if role == "moderator" {
					if featureErr := h.licenseService.IsFeatureEnabled(licensing.FeatureFullRBAC); featureErr != nil {
						c.JSON(http.StatusForbidden, gin.H{
							"error":            "Moderator role requires Pro plan",
							"upgrade_required": true,
							"required_plan":    "PRO",
							"feature":          string(licensing.FeatureFullRBAC),
						})
						return
					}
					break
				}
			}
		}

		// Delete existing roles
		_, err = h.pool.Exec(c.Request.Context(), "DELETE FROM user_roles WHERE user_id = $1", targetUserUUID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update roles"})
			return
		}

		// Insert new roles
		for _, role := range *req.Roles {
			_, err = h.pool.Exec(c.Request.Context(),
				"INSERT INTO user_roles (user_id, role) VALUES ($1, $2)",
				targetUserUUID, role)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to add role"})
				return
			}
		}

		// Increment token_version to invalidate existing tokens
		_, err = h.pool.Exec(c.Request.Context(),
			"UPDATE users SET token_version = COALESCE(token_version, 1) + 1 WHERE id = $1", targetUserUUID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to invalidate user tokens"})
			return
		}
	}

	// Check if anything was actually updated
	if len(setParts) == 0 && req.Roles == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No fields to update"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "User updated successfully"})
}

// UpdateUserRole updates a user's role
// @Summary Update user role
// @Description Add or remove a role from a user
// @Tags admin
// @Accept json
// @Produce json
// @Param id path string true "User ID"
// @Param body body object{role=string,action=string} true "Role update data"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{}
// @Security BearerAuth
// @Router /admin/users/{id}/roles [put]
func (h *AdminHandler) UpdateUserRole(c *gin.Context) {
	userIDStr, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	currentUserID, err := uuid.Parse(userIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	// Check if current user is admin
	if !h.isUserAdmin(c, currentUserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
		return
	}

	targetUserID := c.Param("id")
	targetUserUUID, err := uuid.Parse(targetUserID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid target user ID"})
		return
	}

	// Prevent users from editing themselves
	if currentUserID == targetUserUUID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Cannot edit your own role"})
		return
	}

	var req struct {
		Role   string `json:"role" binding:"required"`
		Action string `json:"action" binding:"required"` // "add" or "remove"
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Check if target user exists
	var userExists bool
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", targetUserUUID).Scan(&userExists)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	if !userExists {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	// Check feature gate for moderator role assignment
	if req.Action == "add" && req.Role == "moderator" && h.licenseService != nil {
		if featureErr := h.licenseService.IsFeatureEnabled(licensing.FeatureFullRBAC); featureErr != nil {
			c.JSON(http.StatusForbidden, gin.H{
				"error":            "Moderator role requires Pro plan",
				"upgrade_required": true,
				"required_plan":    "PRO",
				"feature":          string(licensing.FeatureFullRBAC),
			})
			return
		}
	}

	// Update role
	switch req.Action {
	case "add":
		_, err = h.pool.Exec(c.Request.Context(), `
			INSERT INTO user_roles (user_id, role) VALUES ($1, $2)
			ON CONFLICT (user_id, role) DO NOTHING
		`, targetUserUUID, req.Role)
	case "remove":
		_, err = h.pool.Exec(c.Request.Context(), `
			DELETE FROM user_roles WHERE user_id = $1 AND role = $2
		`, targetUserUUID, req.Role)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid action"})
		return
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update role"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Role updated successfully"})
}

// hashPassword creates a bcrypt hash of the password
func (h *AdminHandler) hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func (h *AdminHandler) isUserAdmin(c *gin.Context, userID uuid.UUID) bool {
	var adminCount int
	err := h.pool.QueryRow(c.Request.Context(), `
		SELECT COUNT(*) FROM user_roles 
		WHERE user_id = $1 AND role = 'admin'
	`, userID).Scan(&adminCount)

	return err == nil && adminCount > 0
}

// DeleteUser performs soft deletion of a user by marking them as deleted
// @Summary Delete user
// @Description Soft delete a user by updating their information and removing roles
// @Tags admin
// @Accept json
// @Produce json
// @Param id path string true "User ID"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{}
// @Router /admin/users/{id} [delete]
func (h *AdminHandler) DeleteUser(c *gin.Context) {
	userID := c.Param("id")
	targetUserUUID, err := uuid.Parse(userID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	// Get current user from JWT context
	currentUser, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not authenticated"})
		return
	}

	currentUserUUID, err := uuid.Parse(currentUser.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid user token"})
		return
	}

	// Prevent self-deletion
	if currentUserUUID == targetUserUUID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Cannot delete your own account"})
		return
	}

	// Check if target user exists
	var userExists bool
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", targetUserUUID).Scan(&userExists)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check user existence"})
		return
	}
	if !userExists {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	// Check if target user is the last admin
	var adminCount int
	err = h.pool.QueryRow(c.Request.Context(), `
		SELECT COUNT(*) FROM user_roles ur 
		JOIN users u ON ur.user_id = u.id 
		WHERE ur.role = 'admin' AND u.id = $1
	`, targetUserUUID).Scan(&adminCount)
	if err == nil && adminCount > 0 {
		// Check if there are other admins
		var totalAdmins int
		err = h.pool.QueryRow(c.Request.Context(), `
			SELECT COUNT(*) FROM user_roles ur 
			JOIN users u ON ur.user_id = u.id 
			WHERE ur.role = 'admin'
		`).Scan(&totalAdmins)
		if err == nil && totalAdmins <= 1 {
			c.JSON(http.StatusForbidden, gin.H{"error": "Cannot delete the last admin user"})
			return
		}
	}

	// Start transaction
	tx, err := h.pool.Begin(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start transaction"})
		return
	}
	defer func() {
		_ = tx.Rollback(c.Request.Context())
	}()

	// Remove user roles
	_, err = tx.Exec(c.Request.Context(),
		"DELETE FROM user_roles WHERE user_id = $1", targetUserUUID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove user roles", "details": err.Error()})
		return
	}

	// Soft delete user by updating their information
	deletedEmail := fmt.Sprintf("deleted*%s", targetUserUUID.String())
	_, err = tx.Exec(c.Request.Context(), `
		UPDATE users 
		SET username = 'Deleted User', 
		    email = $1, 
		    full_name = 'Deleted User',
		    updated_at = NOW()
		WHERE id = $2
	`, deletedEmail, targetUserUUID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to soft delete user", "details": err.Error()})
		return
	}

	// Commit transaction
	if err := tx.Commit(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit transaction"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "User deleted successfully"})
}
