//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"db-flow-backend/internal/handlers"
	"db-flow-backend/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

type dayCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

type keyCount struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type creationResp struct {
	ByDay         []dayCount `json:"by_day"`
	ByDBName      []keyCount `json:"by_dbname"`
	ByUsername    []keyCount `json:"by_username"`
	ByEnvironment []keyCount `json:"by_environment"`
}

type eventDayCount struct {
	Day      string `json:"day"`
	Added    int    `json:"added"`
	Modified int    `json:"modified"`
	Applied  int    `json:"applied"`
	Removed  int    `json:"removed"`
}

type eventsResp struct {
	ByDay         []eventDayCount `json:"by_day"`
	ByUsername    []keyCount      `json:"by_username"`
	ByDBName      []keyCount      `json:"by_dbname"`
	ByEnvironment []keyCount      `json:"by_environment"`
}

func startTestPostgres(t *testing.T) (*postgres.PostgresContainer, *pgxpool.Pool) {
	t.Helper()

	ctx := context.Background()
	container, err := postgres.RunContainer(ctx,
		testcontainers.WithImage("postgres:15-alpine"),
		postgres.WithDatabase("dbflow_test"),
		postgres.WithUsername("test_user"),
		postgres.WithPassword("test_password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(10*time.Second)),
	)
	require.NoError(t, err)

	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	pool, err := pgxpool.New(ctx, connStr)
	require.NoError(t, err)

	t.Cleanup(func() {
		pool.Close()
		_ = container.Terminate(ctx)
	})

	return container, pool
}

func applyMigrations(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	// Run all SQL migrations in lexical order (dbmate-style -- migrate:up / -- migrate:down sections).
	migrationsDir := filepath.Join("..", "db", "migrations")
	files, err := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
	require.NoError(t, err)
	sort.Strings(files)

	ctx := context.Background()
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)

		s := string(b)
		up := extractUpSQL(s)
		if strings.TrimSpace(up) == "" {
			continue
		}

		_, err = pool.Exec(ctx, up)
		if err != nil {
			require.NoError(t, fmt.Errorf("failed migration %s: %w", filepath.Base(f), err))
		}
	}
}

func extractUpSQL(migration string) string {
	// Very small parser: take everything after "-- migrate:up" up to "-- migrate:down".
	upIdx := strings.Index(migration, "-- migrate:up")
	if upIdx == -1 {
		return ""
	}
	rest := migration[upIdx+len("-- migrate:up"):]
	downIdx := strings.Index(rest, "-- migrate:down")
	if downIdx == -1 {
		return rest
	}
	return rest[:downIdx]
}

func statsRouter(pool *pgxpool.Pool, roles []string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()

	// Mimic auth middleware setting roles.
	r.Use(func(c *gin.Context) {
		c.Set("roles", roles)
		c.Next()
	})

	api := r.Group("/api/v1")
	stats := api.Group("/stats")
	stats.Use(middleware.AdminOrModeratorOnly())
	{
		h := handlers.NewStatsHandler(pool)
		stats.GET("/migrations/creation", h.GetMigrationCreationStats)
		stats.GET("/migrations/events", h.GetMigrationEventsStats)
	}

	return r
}

func TestStatsCreation_AdminOnlyAndCounts(t *testing.T) {
	_, pool := startTestPostgres(t)
	applyMigrations(t, pool)

	ctx := context.Background()

	adminID := uuid.New()
	userID := uuid.New()
	envID := uuid.New()
	dbID := uuid.New()

	_, err := pool.Exec(
		ctx,
		`INSERT INTO users (id, email, username, password_hash) VALUES ($1,$2,$3,$4), ($5,$6,$7,$8)`,
		adminID, "admin@example.com", "admin", "x",
		userID, "user@example.com", "user", "x",
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO user_roles (user_id, role) VALUES ($1,'admin')`, adminID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO environments (id, name, description, color) VALUES ($1,'prod',NULL,'#ffffff')`, envID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO databases (id, environment_id, name, host, port, database_name, username, password, ssl_mode, is_active) VALUES ($1,$2,'maindb','localhost',5432,'db','u','p','disable',true)`, dbID, envID)
	require.NoError(t, err)

	// Two migrations on two different days.
	m1 := uuid.New()
	m2 := uuid.New()
	day1 := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 2, 2, 10, 0, 0, 0, time.UTC)

	_, err = pool.Exec(
		ctx,
		`INSERT INTO migrations (id, version, name, description, sql, database_name, author_id, created_at, updated_at)
		VALUES ($1,'20260201000000','M1',NULL,'SELECT 1','maindb',$2,$3,$3),
		       ($4,'20260202000000','M2',NULL,'SELECT 1','maindb',$5,$6,$6)`,
		m1, adminID, day1,
		m2, userID, day2,
	)
	require.NoError(t, err)

	// Deployments for env aggregation
	_, err = pool.Exec(
		ctx,
		`INSERT INTO migration_deployments (id, migration_id, environment_id, database_id, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,'pending',$5,$5), ($6,$7,$8,$9,'pending',$10,$10)`,
		uuid.New(), m1, envID, dbID, day1,
		uuid.New(), m2, envID, dbID, day2,
	)
	require.NoError(t, err)

	from := "2026-02-01"
	to := "2026-02-03"

	// Non-admin blocked
	{
		r := statsRouter(pool, []string{"user"})
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/stats/migrations/creation?from=%s&to=%s", from, to), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	}

	// Moderator OK
	{
		r := statsRouter(pool, []string{"moderator"})
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/stats/migrations/creation?from=%s&to=%s", from, to), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}

	// Admin OK
	{
		r := statsRouter(pool, []string{"admin"})
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/stats/migrations/creation?from=%s&to=%s", from, to), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)

		var resp creationResp
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

		require.GreaterOrEqual(t, len(resp.ByDay), 2)
		// Expect at least 1 count for each day
		foundDay1 := false
		foundDay2 := false
		for _, d := range resp.ByDay {
			if d.Day == "2026-02-01" {
				foundDay1 = true
				require.Equal(t, 1, d.Count)
			}
			if d.Day == "2026-02-02" {
				foundDay2 = true
				require.Equal(t, 1, d.Count)
			}
		}
		require.True(t, foundDay1)
		require.True(t, foundDay2)

		require.NotEmpty(t, resp.ByDBName)
		require.NotEmpty(t, resp.ByUsername)
		require.NotEmpty(t, resp.ByEnvironment)
	}
}

func TestStatsEvents_AdminOnlyAndCounts(t *testing.T) {
	_, pool := startTestPostgres(t)
	applyMigrations(t, pool)

	ctx := context.Background()
	adminID := uuid.New()
	envID := uuid.New()
	dbID := uuid.New()
	migID := uuid.New()

	_, err := pool.Exec(
		ctx,
		`INSERT INTO users (id, email, username, password_hash) VALUES ($1,$2,$3,$4)`,
		adminID, "admin@example.com", "admin", "x",
	)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO user_roles (user_id, role) VALUES ($1,'admin')`, adminID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO environments (id, name, description, color) VALUES ($1,'prod',NULL,'#ffffff')`, envID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO databases (id, environment_id, name, host, port, database_name, username, password, ssl_mode, is_active) VALUES ($1,$2,'maindb','localhost',5432,'db','u','p','disable',true)`, dbID, envID)
	require.NoError(t, err)

	created := time.Date(2026, 2, 5, 10, 0, 0, 0, time.UTC)
	modified := time.Date(2026, 2, 6, 10, 0, 0, 0, time.UTC)
	removed := time.Date(2026, 2, 7, 10, 0, 0, 0, time.UTC)
	applied := time.Date(2026, 2, 6, 12, 0, 0, 0, time.UTC)

	_, err = pool.Exec(
		ctx,
		`INSERT INTO migrations (id, version, name, description, sql, database_name, author_id, created_at, updated_at)
		VALUES ($1,'20260205000000','M1',NULL,'SELECT 1','maindb',$2,$3,$3)`,
		migID, adminID, created,
	)
	require.NoError(t, err)

	// Seed activities
	_, err = pool.Exec(
		ctx,
		`INSERT INTO activities (id, user_id, action_type, resource_type, resource_id, details, created_at)
		VALUES ($1,$2,'create_migration','migration',$3,'x',$4),
		       ($5,$2,'change_migration','migration',$3,'x',$6),
		       ($7,$2,'remove_migration','migration',$3,'x',$8)`,
		uuid.New(), adminID, migID.String(), created,
		uuid.New(), modified,
		uuid.New(), removed,
	)
	require.NoError(t, err)

	// Seed applied deployment
	_, err = pool.Exec(
		ctx,
		`INSERT INTO migration_deployments (id, migration_id, environment_id, database_id, status, applied_at, applied_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,'applied',$5,$6,$5,$5)`,
		uuid.New(), migID, envID, dbID, applied, adminID,
	)
	require.NoError(t, err)

	from := "2026-02-05"
	to := "2026-02-08"

	// Non-admin blocked
	{
		r := statsRouter(pool, []string{"user"})
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/stats/migrations/events?from=%s&to=%s", from, to), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	}

	// Moderator OK
	{
		r := statsRouter(pool, []string{"moderator"})
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/stats/migrations/events?from=%s&to=%s", from, to), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}

	// Admin OK
	{
		r := statsRouter(pool, []string{"admin"})
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/stats/migrations/events?from=%s&to=%s", from, to), nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)

		var resp eventsResp
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.NotEmpty(t, resp.ByDay)

		// Ensure at least one of each event exists
		totAdded := 0
		totModified := 0
		totRemoved := 0
		totApplied := 0
		for _, d := range resp.ByDay {
			totAdded += d.Added
			totModified += d.Modified
			totRemoved += d.Removed
			totApplied += d.Applied
		}
		require.GreaterOrEqual(t, totAdded, 1)
		require.GreaterOrEqual(t, totModified, 1)
		require.GreaterOrEqual(t, totRemoved, 1)
		require.GreaterOrEqual(t, totApplied, 1)

		require.NotEmpty(t, resp.ByUsername)
		require.NotEmpty(t, resp.ByDBName)
		require.NotEmpty(t, resp.ByEnvironment)
	}
}
