package handlers

import (
	"errors"
	"net/http"
	"time"

	"db-flow-backend/internal/middleware"
	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	pool            *pgxpool.Pool
	jwtKey          []byte
	activityHandler *ActivityHandler
}

type RegisterRequest struct {
	Username string `json:"username" binding:"required"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
	FullName string `json:"full_name"`
}

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type AuthResponse struct {
	Token string      `json:"token"`
	User  models.User `json:"user"`
}

func NewAuthHandler(pool *pgxpool.Pool, jwtSecret string, activityHandler *ActivityHandler) *AuthHandler {
	return &AuthHandler{pool: pool, jwtKey: []byte(jwtSecret), activityHandler: activityHandler}
}

// HashPassword creates a bcrypt hash of the password
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

// CheckPasswordHash compares a password with its hash
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// Register creates a new user
// @Summary Register new user
// @Description Create a new user account
// @Tags auth
// @Accept json
// @Produce json
// @Param user body RegisterRequest true "User registration data"
// @Success 201 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 409 {object} map[string]interface{}
// @Router /auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Check if user already exists
	var existingEmail string
	err := h.pool.QueryRow(c.Request.Context(), "SELECT email FROM users WHERE email = $1", req.Email).Scan(&existingEmail)
	if err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "User with this email already exists"})
		return
	}

	// Hash password
	hashedPassword, err := HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Create user
	var userID uuid.UUID
	err = h.pool.QueryRow(c.Request.Context(), `
		INSERT INTO users (username, email, password_hash, full_name) 
		VALUES ($1, $2, $3, $4) 
		RETURNING id
	`, req.Username, req.Email, hashedPassword, req.FullName).Scan(&userID)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "User created successfully",
		"user_id": userID,
	})
}

// Login authenticates a user
// @Summary Login user
// @Description Authenticate user and return JWT token
// @Tags auth
// @Accept json
// @Produce json
// @Param credentials body LoginRequest true "Login credentials"
// @Success 200 {object} AuthResponse
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Get user from database
	var user models.User
	var passwordHash string
	var fullName *string
	var tokenVersion int
	err := h.pool.QueryRow(c.Request.Context(), `
		SELECT id, email, password_hash, full_name, COALESCE(token_version, 1) 
		FROM users 
		WHERE email = $1
	`, req.Email).Scan(&user.ID, &user.Email, &passwordHash, &fullName, &tokenVersion)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Log failed login attempt - user not found
			if h.activityHandler != nil {
				details := "Failed login: user_not_found - email: " + req.Email
				_ = h.activityHandler.LogActivity(c.Request.Context(), uuid.Nil, models.ActivityLogin, "auth", "", details, c)
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": "User not found"})
			return
		}
		// Log failed login attempt - database error
		if h.activityHandler != nil {
			details := "Failed login: database_error - email: " + req.Email + " - error: " + err.Error()
			_ = h.activityHandler.LogActivity(c.Request.Context(), uuid.Nil, models.ActivityLogin, "auth", "", details, c)
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error: " + err.Error()})
		return
	}

	// Initialize profile if full_name exists
	if fullName != nil {
		user.Profile = &models.Profile{FullName: fullName}
	}

	// Check password
	if !CheckPasswordHash(req.Password, passwordHash) {
		// Log failed login attempt - invalid credentials
		if h.activityHandler != nil {
			details := "Failed login: invalid_credentials - email: " + req.Email
			_ = h.activityHandler.LogActivity(c.Request.Context(), user.ID, models.ActivityLogin, "auth", "", details, c)
		}
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials"})
		return
	}

	// Get user roles
	rows, err := h.pool.Query(c.Request.Context(), `
		SELECT role FROM user_roles WHERE user_id = $1
	`, user.ID)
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
	user.Roles = roles

	// Generate JWT token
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

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signedTokenString, err := token.SignedString(h.jwtKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}

	// Log successful login
	if h.activityHandler != nil {
		details := "Successful login - email: " + req.Email
		_ = h.activityHandler.LogActivity(c.Request.Context(), user.ID, models.ActivityLogin, "auth", "", details, c)
	}

	c.JSON(http.StatusOK, AuthResponse{
		Token: signedTokenString,
		User:  user,
	})
}

// UpdatePassword updates user password
// @Summary Update password
// @Description Update authenticated user's password
// @Tags auth
// @Accept json
// @Produce json
// @Param password body map[string]string true "New password"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Security BearerAuth
// @Router /auth/update-password [put]
func (h *AuthHandler) UpdatePassword(c *gin.Context) {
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

	var req struct {
		NewPassword string `json:"new_password" binding:"required,min=6"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Hash new password
	hashedPassword, err := HashPassword(req.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Update password
	_, err = h.pool.Exec(c.Request.Context(), `
		UPDATE users SET password_hash = $1, updated_at = now() 
		WHERE id = $2
	`, hashedPassword, userID)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update password"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Password updated successfully"})
}
