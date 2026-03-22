package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"db-flow-backend/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// MockEnvironmentDatabase implements EnvironmentDatabase for testing
type MockEnvironmentDatabase struct {
	mock.Mock
}

func (m *MockEnvironmentDatabase) GetEnvironments(ctx context.Context) ([]models.Environment, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Environment), args.Error(1)
}

func (m *MockEnvironmentDatabase) GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Environment), args.Error(1)
}

func (m *MockEnvironmentDatabase) CreateEnvironment(ctx context.Context, env *models.Environment) error {
	args := m.Called(ctx, env)
	return args.Error(0)
}

func (m *MockEnvironmentDatabase) CountEnvironments(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}

func setupEnvironmentTestRouter(db EnvironmentDatabase) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	// Mock JWT middleware to set user_id
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "550e8400-e29b-41d4-a716-446655440000")
		c.Next()
	})

	handler := NewEnvironmentHandler(db, nil)

	v1 := router.Group("/api/v1")
	environments := v1.Group("/environments")
	{
		environments.GET("", handler.GetEnvironments)
		environments.POST("", handler.CreateEnvironment)
		environments.GET("/:id", handler.GetEnvironment)
	}

	return router
}

func TestGetEnvironments(t *testing.T) {
	mockDB := new(MockEnvironmentDatabase)
	router := setupEnvironmentTestRouter(mockDB)

	devDesc := "Development environment"
	stagingDesc := "Staging environment"
	expectedEnvironments := []models.Environment{
		{
			ID:          uuid.New(),
			Name:        "Development",
			Description: &devDesc,
			Color:       "#FF0000",
			CreatedBy:   uuidPtr(uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")),
		},
		{
			ID:          uuid.New(),
			Name:        "Staging",
			Description: &stagingDesc,
			Color:       "#00FF00",
			CreatedBy:   uuidPtr(uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")),
		},
	}

	mockDB.On("GetEnvironments", mock.Anything).Return(expectedEnvironments, nil)

	req, _ := http.NewRequest("GET", "/api/v1/environments", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var response []models.Environment
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Len(t, response, 2)
	assert.Equal(t, expectedEnvironments[0].Name, response[0].Name)
	assert.Equal(t, expectedEnvironments[1].Name, response[1].Name)

	mockDB.AssertExpectations(t)
}

func TestCreateEnvironment(t *testing.T) {
	mockDB := new(MockEnvironmentDatabase)
	router := setupEnvironmentTestRouter(mockDB)

	envReq := CreateEnvironmentRequest{
		Name:        "Production",
		Description: "Production environment",
		Color:       "#0000FF",
	}

	// Set up mock expectation
	mockDB.On("CreateEnvironment", mock.Anything, mock.AnythingOfType("*models.Environment")).Return(nil)

	reqBody, _ := json.Marshal(envReq)
	req, _ := http.NewRequest("POST", "/api/v1/environments", bytes.NewBuffer(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	mockDB.AssertCalled(t, "CreateEnvironment", mock.Anything, mock.AnythingOfType("*models.Environment"))
}

func TestGetEnvironment(t *testing.T) {
	mockDB := new(MockEnvironmentDatabase)
	router := setupEnvironmentTestRouter(mockDB)

	testDesc := "Test Description"
	expectedEnvironment := &models.Environment{
		ID:          uuid.New(),
		Name:        "Test Environment",
		Description: &testDesc,
		Color:       "#FF00FF",
		CreatedBy:   uuidPtr(uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")),
	}

	mockDB.On("GetEnvironmentByID", mock.Anything, "test-id").Return(expectedEnvironment, nil)

	req, _ := http.NewRequest("GET", "/api/v1/environments/test-id", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var response models.Environment
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Equal(t, expectedEnvironment.Name, response.Name)
	assert.Equal(t, expectedEnvironment.Description, response.Description)

	mockDB.AssertExpectations(t)
}

func TestCreateEnvironmentValidationError(t *testing.T) {
	mockDB := new(MockEnvironmentDatabase)
	router := setupEnvironmentTestRouter(mockDB)

	// Test missing name
	envReq := CreateEnvironmentRequest{
		Description: "Missing name",
		Color:       "#FF0000",
	}

	reqBody, _ := json.Marshal(envReq)
	req, _ := http.NewRequest("POST", "/api/v1/environments", bytes.NewBuffer(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)

	var errorResponse map[string]string
	err := json.Unmarshal(w.Body.Bytes(), &errorResponse)
	assert.NoError(t, err)
	assert.Contains(t, errorResponse["error"], "Name")
}

func TestGetEnvironmentNotFound(t *testing.T) {
	mockDB := new(MockEnvironmentDatabase)
	router := setupEnvironmentTestRouter(mockDB)

	mockDB.On("GetEnvironmentByID", mock.Anything, "nonexistent-id").Return(nil, assert.AnError)

	req, _ := http.NewRequest("GET", "/api/v1/environments/nonexistent-id", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)

	var errorResponse map[string]string
	err := json.Unmarshal(w.Body.Bytes(), &errorResponse)
	assert.NoError(t, err)
	assert.Equal(t, "Environment not found", errorResponse["error"])

	mockDB.AssertExpectations(t)
}
