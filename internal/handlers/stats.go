package handlers

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type StatsHandler struct {
	pool *pgxpool.Pool
}

func NewStatsHandler(pool *pgxpool.Pool) *StatsHandler {
	return &StatsHandler{pool: pool}
}

type DayCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

type KeyCount struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type MigrationCreationStatsResponse struct {
	ByDay         []DayCount `json:"by_day"`
	ByDBName      []KeyCount `json:"by_dbname"`
	ByUsername    []KeyCount `json:"by_username"`
	ByEnvironment []KeyCount `json:"by_environment"`
}

type MigrationCreationSeriesResponse struct {
	Keys []string                 `json:"keys"`
	Data []map[string]interface{} `json:"data"`
}

type MigrationEventDayCount struct {
	Day      string `json:"day"`
	Added    int    `json:"added"`
	Modified int    `json:"modified"`
	Applied  int    `json:"applied"`
	Removed  int    `json:"removed"`
}

type MigrationEventsStatsResponse struct {
	ByDay         []MigrationEventDayCount `json:"by_day"`
	ByUsername    []KeyCount               `json:"by_username"`
	ByDBName      []KeyCount               `json:"by_dbname"`
	ByEnvironment []KeyCount               `json:"by_environment"`
}

func parseDateRange(c *gin.Context) (time.Time, time.Time, error) {
	fromStr := c.Query("from")
	toStr := c.Query("to")

	if fromStr == "" || toStr == "" {
		to := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		from := to.AddDate(0, 0, -30)
		return from, to, nil
	}

	from, err := time.Parse("2006-01-02", fromStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := time.Parse("2006-01-02", toStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return from, to.Add(24 * time.Hour), nil
}

func (h *StatsHandler) GetMigrationCreationStats(c *gin.Context) {
	from, to, err := parseDateRange(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	resp := MigrationCreationStatsResponse{}

	// by day
	{
		rows, err := h.pool.Query(ctx, `
			SELECT to_char(date_trunc('day', m.created_at), 'YYYY-MM-DD') AS day, COUNT(*)
			FROM migrations m
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 1 ASC
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var d DayCount
			if err := rows.Scan(&d.Day, &d.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByDay = append(resp.ByDay, d)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// by dbname
	{
		rows, err := h.pool.Query(ctx, `
			SELECT COALESCE(NULLIF(m.database_name, ''), 'unknown') AS key, COUNT(*)
			FROM migrations m
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT 50
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var k KeyCount
			if err := rows.Scan(&k.Key, &k.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByDBName = append(resp.ByDBName, k)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// by username
	{
		rows, err := h.pool.Query(ctx, `
			SELECT COALESCE(u.email, 'unknown') AS key, COUNT(*)
			FROM migrations m
			LEFT JOIN users u ON u.id = m.author_id
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT 50
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var k KeyCount
			if err := rows.Scan(&k.Key, &k.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByUsername = append(resp.ByUsername, k)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// by environment (via deployments created at same time window; counts migrations with deployments per env)
	{
		rows, err := h.pool.Query(ctx, `
			SELECT e.name AS key, COUNT(DISTINCT m.id)
			FROM migrations m
			JOIN migration_deployments md ON md.migration_id = m.id
			JOIN environments e ON e.id = md.environment_id
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT 50
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var k KeyCount
			if err := rows.Scan(&k.Key, &k.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByEnvironment = append(resp.ByEnvironment, k)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, resp)
}

func (h *StatsHandler) GetMigrationCreationSeriesStats(c *gin.Context) {
	from, to, err := parseDateRange(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	groupBy := c.DefaultQuery("group_by", "db")
	limit := 5
	if v := c.Query("limit"); v != "" {
		if n, perr := strconv.Atoi(v); perr == nil && n > 0 && n <= 20 {
			limit = n
		}
	}

	ctx := c.Request.Context()

	var keysQuery string
	var seriesQuery string

	switch groupBy {
	case "db":
		keysQuery = `
			SELECT COALESCE(NULLIF(m.database_name, ''), 'unknown') AS key, COUNT(*)::int
			FROM migrations m
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT $3
		`
		seriesQuery = `
			WITH keys AS (
				` + keysQuery + `
			)
			SELECT to_char(date_trunc('day', m.created_at), 'YYYY-MM-DD') AS day,
				COALESCE(NULLIF(m.database_name, ''), 'unknown') AS key,
				COUNT(*)::int AS cnt
			FROM migrations m
			JOIN keys k ON k.key = COALESCE(NULLIF(m.database_name, ''), 'unknown')
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1, 2
			ORDER BY 1 ASC
		`
	case "author":
		keysQuery = `
			SELECT COALESCE(u.email, 'unknown') AS key, COUNT(*)::int
			FROM migrations m
			LEFT JOIN users u ON u.id = m.author_id
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT $3
		`
		seriesQuery = `
			WITH keys AS (
				` + keysQuery + `
			)
			SELECT to_char(date_trunc('day', m.created_at), 'YYYY-MM-DD') AS day,
				COALESCE(u.email, 'unknown') AS key,
				COUNT(*)::int AS cnt
			FROM migrations m
			LEFT JOIN users u ON u.id = m.author_id
			JOIN keys k ON k.key = COALESCE(u.email, 'unknown')
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1, 2
			ORDER BY 1 ASC
		`
	case "environment":
		keysQuery = `
			SELECT COALESCE(e.name, 'unknown') AS key, COUNT(DISTINCT m.id)::int
			FROM migrations m
			JOIN migration_deployments md ON md.migration_id = m.id
			LEFT JOIN environments e ON e.id = md.environment_id
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT $3
		`
		seriesQuery = `
			WITH keys AS (
				` + keysQuery + `
			)
			SELECT to_char(date_trunc('day', m.created_at), 'YYYY-MM-DD') AS day,
				COALESCE(e.name, 'unknown') AS key,
				COUNT(DISTINCT m.id)::int AS cnt
			FROM migrations m
			JOIN migration_deployments md ON md.migration_id = m.id
			LEFT JOIN environments e ON e.id = md.environment_id
			JOIN keys k ON k.key = COALESCE(e.name, 'unknown')
			WHERE m.created_at >= $1 AND m.created_at < $2
			GROUP BY 1, 2
			ORDER BY 1 ASC
		`
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid group_by"})
		return
	}

	keys := make([]string, 0, limit)
	{
		rows, err := h.pool.Query(ctx, keysQuery, from, to, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			var cnt int
			if err := rows.Scan(&key, &cnt); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			if key != "" {
				keys = append(keys, key)
			}
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	resp := MigrationCreationSeriesResponse{Keys: keys, Data: []map[string]interface{}{}}
	if len(keys) == 0 {
		c.JSON(http.StatusOK, resp)
		return
	}

	{
		rows, err := h.pool.Query(ctx, seriesQuery, from, to, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		byDay := map[string]map[string]interface{}{}
		for rows.Next() {
			var day string
			var key string
			var cnt int
			if err := rows.Scan(&day, &key, &cnt); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			m, ok := byDay[day]
			if !ok {
				m = map[string]interface{}{"day": day}
				byDay[day] = m
			}
			m[key] = cnt
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		days := make([]string, 0, len(byDay))
		for d := range byDay {
			days = append(days, d)
		}
		sort.Strings(days)
		for _, d := range days {
			resp.Data = append(resp.Data, byDay[d])
		}
	}

	c.JSON(http.StatusOK, resp)
}

func (h *StatsHandler) GetMigrationEventsStats(c *gin.Context) {
	from, to, err := parseDateRange(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()
	resp := MigrationEventsStatsResponse{}

	// By day from activities (added/modified/removed) + deployments applied
	{
		rows, err := h.pool.Query(ctx, `
			WITH a AS (
				SELECT date_trunc('day', created_at) AS day,
					SUM(CASE WHEN action_type = 'create_migration' THEN 1 ELSE 0 END) AS added,
					SUM(CASE WHEN action_type = 'change_migration' THEN 1 ELSE 0 END) AS modified,
					SUM(CASE WHEN action_type = 'remove_migration' THEN 1 ELSE 0 END) AS removed
				FROM activities
				WHERE created_at >= $1 AND created_at < $2
				GROUP BY 1
			),
			ap AS (
				SELECT date_trunc('day', applied_at) AS day,
					COUNT(*) AS applied
				FROM migration_deployments
				WHERE status = 'applied' AND applied_at IS NOT NULL AND applied_at >= $1 AND applied_at < $2
				GROUP BY 1
			)
			SELECT to_char(COALESCE(a.day, ap.day), 'YYYY-MM-DD') AS day,
				COALESCE(a.added, 0) AS added,
				COALESCE(a.modified, 0) AS modified,
				COALESCE(ap.applied, 0) AS applied,
				COALESCE(a.removed, 0) AS removed
			FROM a
			FULL OUTER JOIN ap ON ap.day = a.day
			ORDER BY 1 ASC
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var d MigrationEventDayCount
			if err := rows.Scan(&d.Day, &d.Added, &d.Modified, &d.Applied, &d.Removed); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByDay = append(resp.ByDay, d)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// By username: union of activities user + applied_by user
	{
		rows, err := h.pool.Query(ctx, `
			WITH act AS (
				SELECT user_id, COUNT(*)::int AS cnt
				FROM activities
				WHERE created_at >= $1 AND created_at < $2
					AND action_type IN ('create_migration', 'change_migration', 'remove_migration')
				GROUP BY user_id
			),
			app AS (
				SELECT applied_by AS user_id, COUNT(*)::int AS cnt
				FROM migration_deployments
				WHERE status = 'applied' AND applied_at IS NOT NULL AND applied_at >= $1 AND applied_at < $2
					AND applied_by IS NOT NULL
				GROUP BY applied_by
			),
			allc AS (
				SELECT user_id, SUM(cnt)::int AS cnt FROM (
					SELECT * FROM act
					UNION ALL
					SELECT * FROM app
				) t
				GROUP BY user_id
			)
			SELECT COALESCE(u.email, 'unknown') AS key, allc.cnt
			FROM allc
			LEFT JOIN users u ON u.id = allc.user_id
			ORDER BY allc.cnt DESC
			LIMIT 50
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var k KeyCount
			if err := rows.Scan(&k.Key, &k.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByUsername = append(resp.ByUsername, k)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// By dbname: applied deployments grouped by database name
	{
		rows, err := h.pool.Query(ctx, `
			SELECT COALESCE(d.name, 'unknown') AS key, COUNT(*)
			FROM migration_deployments md
			LEFT JOIN databases d ON d.id = md.database_id
			WHERE md.status = 'applied' AND md.applied_at IS NOT NULL AND md.applied_at >= $1 AND md.applied_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT 50
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var k KeyCount
			if err := rows.Scan(&k.Key, &k.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByDBName = append(resp.ByDBName, k)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	// By environment: applied deployments grouped by environment
	{
		rows, err := h.pool.Query(ctx, `
			SELECT COALESCE(e.name, 'unknown') AS key, COUNT(*)
			FROM migration_deployments md
			LEFT JOIN environments e ON e.id = md.environment_id
			WHERE md.status = 'applied' AND md.applied_at IS NOT NULL AND md.applied_at >= $1 AND md.applied_at < $2
			GROUP BY 1
			ORDER BY 2 DESC
			LIMIT 50
		`, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var k KeyCount
			if err := rows.Scan(&k.Key, &k.Count); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			resp.ByEnvironment = append(resp.ByEnvironment, k)
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, resp)
}
