package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestAdminOrModeratorOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		roles          []string
		expectedStatus int
		expectedBody   string
	}{
		{
			name:           "Admin role should pass",
			roles:          []string{"admin"},
			expectedStatus: http.StatusOK,
			expectedBody:   "success",
		},
		{
			name:           "Moderator role should pass",
			roles:          []string{"moderator"},
			expectedStatus: http.StatusOK,
			expectedBody:   "success",
		},
		{
			name:           "Admin and moderator roles should pass",
			roles:          []string{"admin", "moderator"},
			expectedStatus: http.StatusOK,
			expectedBody:   "success",
		},
		{
			name:           "User role should fail",
			roles:          []string{"user"},
			expectedStatus: http.StatusForbidden,
			expectedBody:   `{"error":"Admin or moderator access required"}`,
		},
		{
			name:           "User and moderator roles should pass",
			roles:          []string{"user", "moderator"},
			expectedStatus: http.StatusOK,
			expectedBody:   "success",
		},
		{
			name:           "Empty roles should fail",
			roles:          []string{},
			expectedStatus: http.StatusForbidden,
			expectedBody:   `{"error":"Admin or moderator access required"}`,
		},
		{
			name:           "No roles context should fail",
			roles:          nil,
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   `{"error":"User roles not found"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a Gin router
			router := gin.New()

			// Create a middleware chain that sets roles then applies AdminOrModeratorOnly
			router.Use(func(c *gin.Context) {
				if tt.roles != nil {
					c.Set("roles", tt.roles)
				}
				c.Next()
			})
			router.Use(AdminOrModeratorOnly())

			// Add the test handler
			router.GET("/test", func(c *gin.Context) {
				c.String(http.StatusOK, "success")
			})

			// Create and serve request
			req := httptest.NewRequest("GET", "/test", nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			// Check results
			assert.Equal(t, tt.expectedStatus, w.Code)
			assert.Equal(t, tt.expectedBody, w.Body.String())
		})
	}
}

func TestAdminOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		roles          []string
		expectedStatus int
		expectedBody   string
	}{
		{
			name:           "Admin role should pass",
			roles:          []string{"admin"},
			expectedStatus: http.StatusOK,
			expectedBody:   "success",
		},
		{
			name:           "Moderator role should fail",
			roles:          []string{"moderator"},
			expectedStatus: http.StatusForbidden,
			expectedBody:   `{"error":"Admin access required"}`,
		},
		{
			name:           "User role should fail",
			roles:          []string{"user"},
			expectedStatus: http.StatusForbidden,
			expectedBody:   `{"error":"Admin access required"}`,
		},
		{
			name:           "Admin and moderator roles should pass",
			roles:          []string{"admin", "moderator"},
			expectedStatus: http.StatusOK,
			expectedBody:   "success",
		},
		{
			name:           "Empty roles should fail",
			roles:          []string{},
			expectedStatus: http.StatusForbidden,
			expectedBody:   `{"error":"Admin access required"}`,
		},
		{
			name:           "No roles context should fail",
			roles:          nil,
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   `{"error":"User roles not found"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a Gin router
			router := gin.New()

			// Create a middleware chain that sets roles then applies AdminOnly
			router.Use(func(c *gin.Context) {
				if tt.roles != nil {
					c.Set("roles", tt.roles)
				}
				c.Next()
			})
			router.Use(AdminOnly())

			// Add the test handler
			router.GET("/test", func(c *gin.Context) {
				c.String(http.StatusOK, "success")
			})

			// Create and serve request
			req := httptest.NewRequest("GET", "/test", nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			// Check results
			assert.Equal(t, tt.expectedStatus, w.Code)
			assert.Equal(t, tt.expectedBody, w.Body.String())
		})
	}
}

func TestInvalidRolesFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		roles          interface{}
		expectedStatus int
		expectedBody   string
		middleware     gin.HandlerFunc
	}{
		{
			name:           "AdminOrModeratorOnly with string instead of array",
			roles:          "admin",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   `{"error":"Invalid user roles format"}`,
			middleware:     AdminOrModeratorOnly(),
		},
		{
			name:           "AdminOnly with string instead of array",
			roles:          "admin",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   `{"error":"Invalid user roles format"}`,
			middleware:     AdminOnly(),
		},
		{
			name:           "AdminOrModeratorOnly with number instead of array",
			roles:          123,
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   `{"error":"Invalid user roles format"}`,
			middleware:     AdminOrModeratorOnly(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a Gin router
			router := gin.New()

			// Create a middleware chain that sets invalid roles then applies the test middleware
			router.Use(func(c *gin.Context) {
				c.Set("roles", tt.roles)
				c.Next()
			})
			router.Use(tt.middleware)

			// Add the test handler
			router.GET("/test", func(c *gin.Context) {
				c.String(http.StatusOK, "success")
			})

			// Create and serve request
			req := httptest.NewRequest("GET", "/test", nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			// Check results
			assert.Equal(t, tt.expectedStatus, w.Code)
			assert.Equal(t, tt.expectedBody, w.Body.String())
		})
	}
}
