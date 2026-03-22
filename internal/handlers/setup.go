package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type SetupHandler struct {
	pool   *pgxpool.Pool
	jwtKey []byte
}

func NewSetupHandler(pool *pgxpool.Pool, jwtKey []byte) *SetupHandler {
	return &SetupHandler{pool: pool, jwtKey: jwtKey}
}

type SetupStatusResponse struct {
	NeedsSetup bool `json:"needs_setup"`
}

type SetupRequest struct {
	Username string `json:"username" binding:"required,min=3,max=50"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=8"`
	FullName string `json:"full_name,omitempty"`
}

type SetupResponse struct {
	Message string      `json:"message"`
	UserID  string      `json:"user_id"`
	Token   string      `json:"token"`
	User    models.User `json:"user"`
}

// GetSetupStatus checks if system needs initial setup (no users exist)
// @Summary Check setup status
// @Description Check if system needs initial setup (no users exist)
// @Tags setup
// @Accept json
// @Produce json
// @Success 200 {object} SetupStatusResponse
// @Router /system/setup [get]
func (h *SetupHandler) GetSetupStatus(c *gin.Context) {
	var userCount int
	err := h.pool.QueryRow(c.Request.Context(), "SELECT COUNT(*) FROM users").Scan(&userCount)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	c.JSON(http.StatusOK, SetupStatusResponse{
		NeedsSetup: userCount == 0,
	})
}

// SetupSystem creates the first admin user
// @Summary Setup system with first admin
// @Description Create the first admin user when system has no users
// @Tags setup
// @Accept json
// @Produce json
// @Param body body SetupRequest true "Setup data"
// @Success 201 {object} SetupResponse
// @Failure 400 {object} map[string]interface{}
// @Failure 409 {object} map[string]interface{}
// @Router /system/setup [post]
func (h *SetupHandler) SetupSystem(c *gin.Context) {
	var req SetupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Check if system already has users (security check)
	var userCount int
	err := h.pool.QueryRow(c.Request.Context(), "SELECT COUNT(*) FROM users").Scan(&userCount)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	if userCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "System already has users"})
		return
	}

	// Validate email uniqueness
	var existingEmail string
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT email FROM users WHERE email = $1", req.Email).Scan(&existingEmail)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	if existingEmail != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Email already exists"})
		return
	}

	// Validate username uniqueness
	var existingUsername string
	err = h.pool.QueryRow(c.Request.Context(),
		"SELECT username FROM users WHERE username = $1", req.Username).Scan(&existingUsername)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	if existingUsername != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Username already exists"})
		return
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Create user with admin role
	userID := uuid.New()
	tokenVersion := 1

	tx, err := h.pool.Begin(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to begin transaction"})
		return
	}
	defer func() {
		if err := tx.Rollback(c.Request.Context()); err != nil {
			// Log rollback error but don't mask the original transaction error
			fmt.Printf("Warning: failed to rollback transaction: %v\n", err)
		}
	}()

	// Insert user
	_, err = tx.Exec(c.Request.Context(), `
		INSERT INTO users (id, username, email, password_hash, full_name, token_version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
	`, userID, req.Username, req.Email, string(hashedPassword), req.FullName, tokenVersion, time.Now())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	// Insert admin role
	_, err = tx.Exec(c.Request.Context(), `
		INSERT INTO user_roles (user_id, role, created_at)
		VALUES ($1, 'admin', $2)
	`, userID, time.Now())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assign admin role"})
		return
	}

	// Commit transaction
	if err := tx.Commit(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit transaction"})
		return
	}

	// Generate JWT token for immediate login
	expirationTime := time.Now().Add(24 * time.Hour)

	// Create JWT claims
	claims := jwt.MapClaims{
		"user_id":       userID.String(),
		"email":         req.Email,
		"roles":         []string{"admin"},
		"token_version": tokenVersion,
		"exp":           expirationTime.Unix(),
		"iat":           time.Now().Unix(),
	}

	// Create token
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signedTokenString, err := token.SignedString(h.jwtKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}

	// Return success response with token
	c.JSON(http.StatusCreated, SetupResponse{
		Message: "System setup completed successfully",
		UserID:  userID.String(),
		Token:   signedTokenString,
		User: models.User{
			ID:      userID,
			Email:   req.Email,
			Profile: &models.Profile{FullName: &req.FullName},
			Roles:   []models.AppRole{models.RoleAdmin},
		},
	})
}
