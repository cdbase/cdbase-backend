package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"db-flow-backend/internal/models"
	"db-flow-backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// MockMigrationDatabase implements MigrationDatabase for testing
type MockMigrationDatabase struct {
	mock.Mock
}

func (m *MockMigrationDatabase) GetSQLValidationRuleGroupsWithRules(ctx context.Context, databaseType *string) ([]models.SQLValidationRuleGroupWithRules, error) {
	args := m.Called(ctx, databaseType)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]models.SQLValidationRuleGroupWithRules), args.Error(1)
}

func (m *MockMigrationDatabase) GetMigrations(ctx context.Context) ([]models.MigrationWithAuthor, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.MigrationWithAuthor), args.Error(1)
}

func (m *MockMigrationDatabase) GetEnvironments(ctx context.Context) ([]models.Environment, error) {
	args := m.Called(ctx)
	return args.Get(0).([]models.Environment), args.Error(1)
}

func (m *MockMigrationDatabase) GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error) {
	args := m.Called(ctx, id)
	return args.Get(0).(*models.Environment), args.Error(1)
}

func (m *MockMigrationDatabase) CreateEnvironment(ctx context.Context, env *models.Environment) error {
	args := m.Called(ctx, env)
	return args.Error(0)
}

func (m *MockMigrationDatabase) GetMigrationByID(ctx context.Context, id string) (*models.MigrationWithAuthor, error) {
	args := m.Called(ctx, id)
	return args.Get(0).(*models.MigrationWithAuthor), args.Error(1)
}

func (m *MockMigrationDatabase) CreateMigration(ctx context.Context, migration *models.Migration) error {
	args := m.Called(ctx, migration)
	return args.Error(0)
}

func (m *MockMigrationDatabase) UpdateMigration(ctx context.Context, migration *models.Migration) error {
	args := m.Called(ctx, migration)
	return args.Error(0)
}

func (m *MockMigrationDatabase) DeleteMigration(ctx context.Context, id string) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *MockMigrationDatabase) GetMigrationDeployments(ctx context.Context, migrationID string) ([]models.MigrationDeploymentWithEnvironment, error) {
	args := m.Called(ctx, migrationID)
	return args.Get(0).([]models.MigrationDeploymentWithEnvironment), args.Error(1)
}

func (m *MockMigrationDatabase) CreateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error {
	args := m.Called(ctx, deployment)
	return args.Error(0)
}

func (m *MockMigrationDatabase) UpdateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error {
	args := m.Called(ctx, deployment)
	return args.Error(0)
}

func (m *MockMigrationDatabase) GetDatabasesByEnvironment(ctx context.Context, environmentID string) ([]models.Database, error) {
	args := m.Called(ctx, environmentID)
	return args.Get(0).([]models.Database), args.Error(1)
}

func (m *MockMigrationDatabase) GetSlackSettings(ctx context.Context) (*models.SlackSettings, error) {
	args := m.Called(ctx)
	return args.Get(0).(*models.SlackSettings), args.Error(1)
}

func (m *MockMigrationDatabase) GetUserByID(ctx context.Context, id string) (*models.User, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.User), args.Error(1)
}

func setupMigrationTestRouter(db MigrationDatabase) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	// Mock JWT middleware to set user_id
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "550e8400-e29b-41d4-a716-446655440000")
		c.Next()
	})

	handler := NewMigrationHandler(db, nil, services.NewSlackService("http://localhost:8081"))

	v1 := router.Group("/api/v1")
	migrations := v1.Group("/migrations")
	{
		migrations.GET("", handler.GetMigrations)
		migrations.POST("", handler.CreateMigration)
		migrations.GET("/:id", handler.GetMigration)
		migrations.POST("/:id/approve/:env_id", handler.ApproveMigration)
		migrations.POST("/:id/reject/:env_id", handler.RejectMigration)
		migrations.POST("/:id/apply/:env_id", handler.ApplyMigration)
	}

	return router
}

func TestApplyMigration(t *testing.T) {
	mockDB := new(MockMigrationDatabase)
	router := setupMigrationTestRouter(mockDB)

	migrationID := "550e8400-e29b-41d4-a716-446655440001"
	environmentID := "550e8400-e29b-41d4-a716-446655440002"
	databaseID := "550e8400-e29b-41d4-a716-446655440003"
	userID := "550e8400-e29b-41d4-a716-446655440000"

	// Mock the migration lookup
	migration := models.MigrationWithAuthor{
		Migration: models.Migration{
			ID:   uuid.MustParse(migrationID),
			Name: "Test Migration",
		},
	}

	// Mock the existing deployment check
	existingDeployments := []models.MigrationDeploymentWithEnvironment{
		{
			MigrationDeployment: models.MigrationDeployment{
				ID:            uuid.MustParse("550e8400-e29b-41d4-a716-446655440004"),
				MigrationID:   uuid.MustParse(migrationID),
				EnvironmentID: uuid.MustParse(environmentID),
				DatabaseID:    uuidPtr(uuid.MustParse(databaseID)),
				Status:        models.StatusApproved,
			},
			Database: &models.Database{
				ID:   uuid.MustParse(databaseID),
				Name: "test_db",
			},
		},
	}

	mockDB.On("GetMigrationByID", mock.Anything, migrationID).Return(&migration, nil)
	mockDB.On("GetMigrationDeployments", mock.Anything, migrationID).Return(existingDeployments, nil)
	mockDB.On("UpdateMigrationDeployment", mock.Anything, mock.MatchedBy(func(d *models.MigrationDeployment) bool {
		return d.Status == models.StatusApplied && d.AppliedBy.String() == userID
	})).Return(nil)
	mockDB.On("GetSlackSettings", mock.Anything).Return(&models.SlackSettings{}, nil)

	// Test case 1: Apply with database name (Strategy 1)
	reqBody1 := []byte(`{"database_name": "test_db"}`)

	// We need to mock GetDatabasesByEnvironment for Strategy 1
	mockDB.On("GetDatabasesByEnvironment", mock.Anything, environmentID).Return([]models.Database{
		{
			ID:   uuid.MustParse(databaseID),
			Name: "test_db",
		},
	}, nil)

	req1, _ := http.NewRequest("POST", "/api/v1/migrations/"+migrationID+"/apply/"+environmentID, bytes.NewBuffer(reqBody1))
	req1.Header.Set("Content-Type", "application/json")

	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)

	assert.Equal(t, http.StatusOK, w1.Code)

	// Test case 2: Apply without database name (Strategy 2)
	reqBody2 := []byte(`{}`) // Empty JSON or no database_name

	req2, _ := http.NewRequest("POST", "/api/v1/migrations/"+migrationID+"/apply/"+environmentID, bytes.NewBuffer(reqBody2))
	req2.Header.Set("Content-Type", "application/json")

	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)

	assert.Equal(t, http.StatusOK, w2.Code)

	mockDB.AssertExpectations(t)
}

func TestGetMigrations(t *testing.T) {
	mockDB := new(MockMigrationDatabase)
	router := setupMigrationTestRouter(mockDB)

	testDesc := "Test Description"
	expectedMigrations := []models.MigrationWithAuthor{
		{
			Migration: models.Migration{
				ID:          uuid.New(),
				Version:     "20231201000000",
				Name:        "Test Migration",
				Description: &testDesc,
				SQL:         "CREATE TABLE test (id SERIAL PRIMARY KEY);",
				AuthorID:    uuid.MustParse("550e8400-e29b-41d4-a716-446655440000"),
			},
		},
	}

	mockDB.On("GetMigrations", mock.Anything).Return(expectedMigrations, nil)
	mockDB.On("GetMigrationDeployments", mock.Anything, mock.Anything).Return([]models.MigrationDeploymentWithEnvironment{}, nil)

	req, _ := http.NewRequest("GET", "/api/v1/migrations", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var response []models.MigrationWithAuthor
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Len(t, response, 1)
	assert.Equal(t, expectedMigrations[0].Version, response[0].Version)

	mockDB.AssertExpectations(t)
}

func TestCreateMigration(t *testing.T) {
	mockDB := new(MockMigrationDatabase)
	router := setupMigrationTestRouter(mockDB)

	migrationReq := CreateMigrationRequest{
		Version:     "20231201000001",
		Name:        "New Migration",
		Description: "New Description",
		SQL:         "CREATE TABLE new_table (id SERIAL PRIMARY KEY);",
	}

	// Set up mock expectation
	mockDB.On("CreateMigration", mock.Anything, mock.AnythingOfType("*models.Migration")).Return(nil)
	mockDB.On("GetSlackSettings", mock.Anything).Return(&models.SlackSettings{}, nil) // Mock Slack settings call
	mockDB.On("GetUserByID", mock.Anything, mock.Anything).Return(&models.User{Email: "test@example.com"}, nil)

	reqBody, _ := json.Marshal(migrationReq)
	req, _ := http.NewRequest("POST", "/api/v1/migrations", bytes.NewBuffer(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	mockDB.AssertCalled(t, "CreateMigration", mock.Anything, mock.AnythingOfType("*models.Migration"))
}

func TestGetMigration(t *testing.T) {
	mockDB := new(MockMigrationDatabase)
	router := setupMigrationTestRouter(mockDB)

	singleDesc := "Single Description"
	migrationID := uuid.New()
	expectedMigration := &models.MigrationWithAuthor{
		Migration: models.Migration{
			ID:          migrationID,
			Version:     "20231201000002",
			Name:        "Single Migration",
			Description: &singleDesc,
			SQL:         "CREATE TABLE single_table (id SERIAL PRIMARY KEY);",
			AuthorID:    uuid.MustParse("550e8400-e29b-41d4-a716-446655440000"),
		},
	}

	expectedDeployments := []models.MigrationDeploymentWithEnvironment{
		{
			MigrationDeployment: models.MigrationDeployment{
				ID:            uuid.New(),
				MigrationID:   migrationID,
				EnvironmentID: uuid.New(),
				Status:        models.StatusPending,
			},
			Environment: models.Environment{
				ID:    uuid.New(),
				Name:  "Test Environment",
				Color: "#3b82f6",
			},
		},
	}

	// Set up the migration with deployments loaded (as GetMigrationByID does internally)
	expectedMigration.MigrationDeployments = []models.MigrationDeployment{
		expectedDeployments[0].MigrationDeployment,
	}

	mockDB.On("GetMigrationByID", mock.Anything, "test-id").Return(expectedMigration, nil)
	mockDB.On("GetMigrationDeployments", mock.Anything, "test-id").Return(expectedDeployments, nil)

	req, _ := http.NewRequest("GET", "/api/v1/migrations/test-id", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var response models.MigrationWithAuthor
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Equal(t, expectedMigration.Version, response.Version)
	assert.Len(t, response.MigrationDeployments, 1)

	mockDB.AssertExpectations(t)
}

func TestApproveMigration(t *testing.T) {
	mockDB := new(MockMigrationDatabase)
	router := setupMigrationTestRouter(mockDB)

	migrationID := "550e8400-e29b-41d4-a716-446655440001"
	environmentID := "550e8400-e29b-41d4-a716-446655440002"

	// Mock the migration lookup
	migration := models.MigrationWithAuthor{
		Migration: models.Migration{
			ID:   uuid.MustParse(migrationID),
			Name: "Test Migration",
		},
	}

	// Mock the existing deployment check
	existingDeployments := []models.MigrationDeploymentWithEnvironment{
		{
			MigrationDeployment: models.MigrationDeployment{
				ID:            uuid.MustParse("550e8400-e29b-41d4-a716-446655440003"),
				MigrationID:   uuid.MustParse(migrationID),
				EnvironmentID: uuid.MustParse(environmentID),
				Status:        models.StatusPending,
			},
		},
	}

	mockDB.On("GetMigrationByID", mock.Anything, migrationID).Return(&migration, nil)
	mockDB.On("GetMigrationDeployments", mock.Anything, migrationID).Return(existingDeployments, nil)
	mockDB.On("UpdateMigrationDeployment", mock.Anything, mock.AnythingOfType("*models.MigrationDeployment")).Return(nil)
	mockDB.On("GetSlackSettings", mock.Anything).Return(&models.SlackSettings{}, nil) // Mock Slack settings call
	mockDB.On("GetUserByID", mock.Anything, mock.Anything).Return(&models.User{Email: "test@example.com"}, nil)

	req, _ := http.NewRequest("POST", "/api/v1/migrations/"+migrationID+"/approve/"+environmentID, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	mockDB.AssertExpectations(t)
}

func TestRejectMigration(t *testing.T) {
	mockDB := new(MockMigrationDatabase)
	router := setupMigrationTestRouter(mockDB)

	migrationID := "550e8400-e29b-41d4-a716-446655440001"
	environmentID := "550e8400-e29b-41d4-a716-446655440002"
	userID := "550e8400-e29b-41d4-a716-446655440000"

	// Mock the migration lookup
	migration := models.MigrationWithAuthor{
		Migration: models.Migration{
			ID:       uuid.MustParse(migrationID),
			Name:     "Test Migration",
			AuthorID: uuid.MustParse(userID),
		},
	}

	// Mock the existing deployment check
	existingDeployments := []models.MigrationDeploymentWithEnvironment{
		{
			MigrationDeployment: models.MigrationDeployment{
				ID:            uuid.MustParse("550e8400-e29b-41d4-a716-446655440003"),
				MigrationID:   uuid.MustParse(migrationID),
				EnvironmentID: uuid.MustParse(environmentID),
				Status:        models.StatusPending,
			},
		},
	}

	reasonReq := struct {
		Reason string `json:"reason"`
	}{
		Reason: "Test rejection reason",
	}

	// Set up mock expectations
	mockDB.On("GetMigrationByID", mock.Anything, migrationID).Return(&migration, nil)
	mockDB.On("GetMigrationDeployments", mock.Anything, migrationID).Return(existingDeployments, nil)
	mockDB.On("UpdateMigrationDeployment", mock.Anything, mock.AnythingOfType("*models.MigrationDeployment")).Return(nil)

	reqBody, _ := json.Marshal(reasonReq)
	req, _ := http.NewRequest("POST", "/api/v1/migrations/"+migrationID+"/reject/"+environmentID, bytes.NewBuffer(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	mockDB.AssertExpectations(t)
}
