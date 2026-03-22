package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"db-flow-backend/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
)

type SSOTestSuite struct {
	suite.Suite
	handler *SSOHandler
	router  *gin.Engine
}

func (suite *SSOTestSuite) SetupTest() {
	gin.SetMode(gin.TestMode)
	suite.router = gin.New()

	// Note: For unit tests, we'll focus on JWT validation and basic functionality
	// Database operations will be tested in integration tests with testcontainers
	cfg := config.Load()
	suite.handler = NewSSOHandler(nil, "test-jwt-secret-key", cfg, nil)

	// Setup routes
	suite.router.GET("/api/v1/admin/sso/settings", suite.mockAuthMiddleware(), suite.handler.GetSSOSettings)
	suite.router.PUT("/api/v1/admin/sso/settings/:provider", suite.mockAuthMiddleware(), suite.handler.UpdateSSOSettings)
	suite.router.GET("/api/v1/sso/status", suite.handler.GetSSOStatus)
	suite.router.GET("/api/v1/sso/google/auth", suite.handler.GoogleAuth)
	suite.router.GET("/api/v1/sso/google/callback", suite.handler.GoogleCallback)
}

// mockAuthMiddleware simulates JWT authentication for testing
func (suite *SSOTestSuite) mockAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Set mock user ID for admin tests
		c.Set("user_id", "550e8400-e29b-41d4-a716-446655440000")
		c.Next()
	}
}

func TestSSOTestSuite(t *testing.T) {
	suite.Run(t, new(SSOTestSuite))
}

func (suite *SSOTestSuite) TestGenerateRandomPassword() {
	password := generateRandomPassword()
	assert.Len(suite.T(), password, 16)

	// Test that multiple calls generate different passwords
	password2 := generateRandomPassword()
	assert.NotEqual(suite.T(), password, password2)
}

func (suite *SSOTestSuite) TestJWTTokenCreationAndValidation() {
	// Test creating and validating JWT tokens
	userID := uuid.New().String()
	email := "test@example.com"

	// Create token
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": userID,
		"email":   email,
		"exp":     time.Now().Add(time.Hour).Unix(),
		"iat":     time.Now().Unix(),
	})

	tokenString, err := token.SignedString(suite.handler.jwtKey)
	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), tokenString)

	// Parse and validate token
	parsedToken, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, assert.AnError
		}
		return suite.handler.jwtKey, nil
	})

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), parsedToken.Valid)

	claims, ok := parsedToken.Claims.(jwt.MapClaims)
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), userID, claims["user_id"])
	assert.Equal(suite.T(), email, claims["email"])
}

func (suite *SSOTestSuite) TestJWTToken_Expired() {
	// Create expired token
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": uuid.New().String(),
		"email":   "test@example.com",
		"exp":     time.Now().Add(-time.Hour).Unix(), // Expired
		"iat":     time.Now().Add(-2 * time.Hour).Unix(),
	})

	tokenString, err := token.SignedString(suite.handler.jwtKey)
	assert.NoError(suite.T(), err)

	// Try to parse expired token
	parsedToken, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		return suite.handler.jwtKey, nil
	})

	assert.Error(suite.T(), err)
	assert.False(suite.T(), parsedToken.Valid)
}

func (suite *SSOTestSuite) TestJWTToken_InvalidSignature() {
	// Create token with different secret
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": uuid.New().String(),
		"email":   "test@example.com",
		"exp":     time.Now().Add(time.Hour).Unix(),
		"iat":     time.Now().Unix(),
	})

	wrongSecret := []byte("wrong-secret-key")
	tokenString, err := token.SignedString(wrongSecret)
	assert.NoError(suite.T(), err)

	// Try to parse with correct handler secret
	parsedToken, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		return suite.handler.jwtKey, nil
	})

	assert.Error(suite.T(), err)
	assert.False(suite.T(), parsedToken.Valid)
}

func (suite *SSOTestSuite) TestGetSSOStatus_NoDatabase() {
	suite.T().Skip("Skipping database-dependent test - will be tested in integration tests with testcontainers")
}

func (suite *SSOTestSuite) TestGetSSOSettings_NoDatabase() {
	suite.T().Skip("Skipping database-dependent test - will be tested in integration tests with testcontainers")
}

func (suite *SSOTestSuite) TestUpdateSSOSettings_NoDatabase() {
	suite.T().Skip("Skipping database-dependent test - will be tested in integration tests with testcontainers")
}

func (suite *SSOTestSuite) TestGoogleAuth_NoDatabase() {
	suite.T().Skip("Skipping database-dependent test - will be tested in integration tests with testcontainers")
}

func (suite *SSOTestSuite) TestGoogleCallback_NoDatabase() {
	suite.T().Skip("Skipping database-dependent test - will be tested in integration tests with testcontainers")
}

func (suite *SSOTestSuite) TestUpdateSSOSettings_InvalidRequest() {
	// Test with invalid JSON
	req, _ := http.NewRequest("PUT", "/api/v1/admin/sso/settings/google", bytes.NewBuffer([]byte("invalid-json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	suite.router.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)

	var response map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Contains(suite.T(), response, "error")
}

func (suite *SSOTestSuite) TestUpdateSSOSettings_MissingRequiredFields() {
	// Test enabling SSO without required fields
	reqBody := map[string]interface{}{
		"enabled":       true,
		"client_id":     "", // Missing
		"client_secret": "", // Missing
	}

	reqBodyBytes, _ := json.Marshal(reqBody)
	req, _ := http.NewRequest("PUT", "/api/v1/admin/sso/settings/google", bytes.NewBuffer(reqBodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	suite.router.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)

	var response map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Contains(suite.T(), response, "error")
}
