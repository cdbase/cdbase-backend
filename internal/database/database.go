package database

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"db-flow-backend/internal/config"
	"db-flow-backend/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type Database struct {
	Pool *pgxpool.Pool
}

func NewDatabase(cfg *config.Config) (*Database, error) {
	var pool *pgxpool.Pool
	var err error

	// Retry connection with exponential backoff
	maxRetries := 10
	baseDelay := 2 * time.Second

	for attempt := 0; attempt < maxRetries; attempt++ {
		pool, err = pgxpool.New(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Printf("Attempt %d: unable to create connection pool: %v", attempt+1, err)
		} else {
			// Try to ping the database
			if pingErr := pool.Ping(context.Background()); pingErr != nil {
				log.Printf("Attempt %d: unable to ping database: %v", attempt+1, pingErr)
				pool.Close()
				err = pingErr
			} else {
				log.Println("Database connected successfully")
				return &Database{Pool: pool}, nil
			}
		}

		if attempt < maxRetries-1 {
			delay := baseDelay * time.Duration(1<<uint(attempt))
			log.Printf("Retrying database connection in %v (attempt %d/%d)", delay, attempt+2, maxRetries)
			time.Sleep(delay)
		}
	}

	return nil, fmt.Errorf("failed to connect to database after %d attempts: %w", maxRetries, err)
}

func (d *Database) Close() {
	d.Pool.Close()
}

func (d *Database) GetProfiles(ctx context.Context) ([]models.Profile, error) {
	query := `SELECT id, user_id, full_name, avatar_url, created_at, updated_at FROM profiles`
	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var profiles []models.Profile
	for rows.Next() {
		var profile models.Profile
		if err := rows.Scan(
			&profile.ID,
			&profile.UserID,
			&profile.FullName,
			&profile.AvatarURL,
			&profile.CreatedAt,
			&profile.UpdatedAt,
		); err != nil {
			return nil, err
		}
		profiles = append(profiles, profile)
	}

	return profiles, rows.Err()
}

func (d *Database) GetProfileByUserID(ctx context.Context, userID string) (*models.Profile, error) {
	query := `SELECT id, user_id, full_name, avatar_url, created_at, updated_at FROM profiles WHERE user_id = $1`
	var profile models.Profile
	err := d.Pool.QueryRow(ctx, query, userID).Scan(
		&profile.ID,
		&profile.UserID,
		&profile.FullName,
		&profile.AvatarURL,
		&profile.CreatedAt,
		&profile.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &profile, nil
}

func (d *Database) GetUserByID(ctx context.Context, id string) (*models.User, error) {
	query := `SELECT id, email, google_id FROM users WHERE id = $1`
	var user models.User
	err := d.Pool.QueryRow(ctx, query, id).Scan(
		&user.ID,
		&user.Email,
		&user.GoogleID,
	)
	if err != nil {
		return nil, err
	}

	// Also fetch profile
	profile, err := d.GetProfileByUserID(ctx, id)
	if err == nil {
		user.Profile = profile
	}

	// Fetch roles (simplified for now, ideally should join or separate query)
	// For now we skip roles as we primarily need email

	return &user, nil
}

func (d *Database) CreateProfile(ctx context.Context, profile *models.Profile) error {
	query := `INSERT INTO profiles (user_id, full_name, avatar_url) VALUES ($1, $2, $3) RETURNING id, created_at, updated_at`
	return d.Pool.QueryRow(ctx, query, profile.UserID, profile.FullName, profile.AvatarURL).Scan(
		&profile.ID,
		&profile.CreatedAt,
		&profile.UpdatedAt,
	)
}

func (d *Database) GetEnvironments(ctx context.Context) ([]models.Environment, error) {
	query := `SELECT id, name, description, color, created_by, created_at, updated_at FROM environments ORDER BY name`
	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var environments []models.Environment
	for rows.Next() {
		var env models.Environment
		if err := rows.Scan(
			&env.ID,
			&env.Name,
			&env.Description,
			&env.Color,
			&env.CreatedBy,
			&env.CreatedAt,
			&env.UpdatedAt,
		); err != nil {
			return nil, err
		}
		environments = append(environments, env)
	}

	return environments, rows.Err()
}

func (d *Database) GetEnvironmentByID(ctx context.Context, id string) (*models.Environment, error) {
	query := `SELECT id, name, description, color, created_by, created_at, updated_at FROM environments WHERE id = $1`
	var env models.Environment
	err := d.Pool.QueryRow(ctx, query, id).Scan(
		&env.ID,
		&env.Name,
		&env.Description,
		&env.Color,
		&env.CreatedBy,
		&env.CreatedAt,
		&env.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &env, nil
}

func (d *Database) CreateEnvironment(ctx context.Context, env *models.Environment) error {
	query := `INSERT INTO environments (name, description, color, created_by) VALUES ($1, $2, $3, $4) RETURNING id, created_at, updated_at`
	return d.Pool.QueryRow(ctx, query, env.Name, env.Description, env.Color, env.CreatedBy).Scan(
		&env.ID,
		&env.CreatedAt,
		&env.UpdatedAt,
	)
}

func (d *Database) GetMigrations(ctx context.Context) ([]models.MigrationWithAuthor, error) {
	query := `
		SELECT
			m.id, m.version, m.name, m.description, m.sql, m.database_name, m.author_id, m.created_at, m.updated_at,
			u.id as user_id, u.email
		FROM migrations m
		LEFT JOIN users u ON m.author_id = u.id
		WHERE m.deleted_at IS NULL
		ORDER BY m.created_at DESC`
	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var migrations []models.MigrationWithAuthor
	for rows.Next() {
		var migration models.MigrationWithAuthor
		var userID uuid.UUID
		var userEmail string

		if err := rows.Scan(
			&migration.ID,
			&migration.Version,
			&migration.Name,
			&migration.Description,
			&migration.SQL,
			&migration.DatabaseName,
			&migration.AuthorID,
			&migration.CreatedAt,
			&migration.UpdatedAt,
			&userID,
			&userEmail,
		); err != nil {
			return nil, err
		}

		// Set author information if available
		if userID != uuid.Nil {
			migration.Author = &models.User{
				ID:      userID,
				Email:   userEmail,
				Profile: nil, // No profile data available
			}
		}

		migrations = append(migrations, migration)
	}

	return migrations, rows.Err()
}

func (d *Database) GetMigrationByID(ctx context.Context, id string) (*models.MigrationWithAuthor, error) {
	query := `
		SELECT
			m.id, m.version, m.name, m.description, m.sql, m.database_name, m.author_id, m.created_at, m.updated_at,
			u.id as user_id, u.email
		FROM migrations m
		LEFT JOIN users u ON m.author_id = u.id
		WHERE m.id = $1`
	var migration models.MigrationWithAuthor
	var userID uuid.UUID
	var userEmail string

	err := d.Pool.QueryRow(ctx, query, id).Scan(
		&migration.ID,
		&migration.Version,
		&migration.Name,
		&migration.Description,
		&migration.SQL,
		&migration.DatabaseName,
		&migration.AuthorID,
		&migration.CreatedAt,
		&migration.UpdatedAt,
		&userID,
		&userEmail,
	)
	if err != nil {
		return nil, err
	}

	// Set author information if available
	if userID != uuid.Nil {
		migration.Author = &models.User{
			ID:      userID,
			Email:   userEmail,
			Profile: nil, // No profile data available
		}
	}

	// Load deployments for this migration
	deployments, err := d.GetMigrationDeployments(ctx, id)
	if err != nil {
		// Don't fail the entire migration query if deployments fail
		log.Printf("Warning: Failed to load deployments for migration %s: %v", id, err)
		deployments = []models.MigrationDeploymentWithEnvironment{}
	}

	// Convert to MigrationDeployment structs
	migrationDeployments := make([]models.MigrationDeployment, len(deployments))
	for i, dep := range deployments {
		migrationDeployments[i] = dep.MigrationDeployment
	}
	migration.MigrationDeployments = migrationDeployments

	return &migration, nil
}

func (d *Database) CreateActivity(ctx context.Context, activity *models.Activity) error {
	query := `
		INSERT INTO activities (id, user_id, action_type, resource_type, resource_id, details, ip_address, user_agent, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	_, err := d.Pool.Exec(ctx, query,
		activity.ID,
		activity.UserID,
		activity.ActionType,
		activity.ResourceType,
		activity.ResourceID,
		activity.Details,
		activity.IPAddress,
		activity.UserAgent,
		activity.CreatedAt,
	)
	return err
}

func (d *Database) GetActivities(ctx context.Context, limit int, offset int) ([]models.ActivityWithUser, error) {
	query := `
		SELECT
			a.id, a.user_id, a.action_type, a.resource_type, a.resource_id, a.details, a.ip_address, a.user_agent, a.created_at,
			u.email
		FROM activities a
		LEFT JOIN users u ON a.user_id = u.id
		ORDER BY a.created_at DESC
		LIMIT $1 OFFSET $2`

	rows, err := d.Pool.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var activities []models.ActivityWithUser
	for rows.Next() {
		var activity models.ActivityWithUser
		var userEmail string

		if err := rows.Scan(
			&activity.ID,
			&activity.UserID,
			&activity.ActionType,
			&activity.ResourceType,
			&activity.ResourceID,
			&activity.Details,
			&activity.IPAddress,
			&activity.UserAgent,
			&activity.CreatedAt,
			&userEmail,
		); err != nil {
			return nil, err
		}

		// Set user information if available
		if activity.UserID != uuid.Nil {
			activity.User = &models.User{
				ID:      activity.UserID,
				Email:   userEmail,
				Profile: nil,
			}
		}

		activities = append(activities, activity)
	}

	return activities, rows.Err()
}

func (d *Database) CreateMigration(ctx context.Context, migration *models.Migration) error {
	query := `INSERT INTO migrations (version, name, description, sql, database_name, author_id) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at, updated_at`
	return d.Pool.QueryRow(ctx, query, migration.Version, migration.Name, migration.Description, migration.SQL, migration.DatabaseName, migration.AuthorID).Scan(
		&migration.ID,
		&migration.CreatedAt,
		&migration.UpdatedAt,
	)
}

func (d *Database) DeleteMigration(ctx context.Context, id string) error {
	query := `UPDATE migrations SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`
	_, err := d.Pool.Exec(ctx, query, id)
	return err
}

func (d *Database) UpdateMigration(ctx context.Context, migration *models.Migration) error {
	query := `UPDATE migrations SET version = $1, name = $2, description = $3, sql = $4, database_name = $5, author_id = $6, updated_at = NOW() WHERE id = $7 RETURNING updated_at`
	return d.Pool.QueryRow(
		ctx,
		query,
		migration.Version,
		migration.Name,
		migration.Description,
		migration.SQL,
		migration.DatabaseName,
		migration.AuthorID,
		migration.ID,
	).Scan(&migration.UpdatedAt)
}

func (d *Database) GetMigrationDeployments(ctx context.Context, migrationID string) ([]models.MigrationDeploymentWithEnvironment, error) {
	query := `
		SELECT
			md.id, md.migration_id, md.environment_id, md.database_id, md.status, md.approved_by, md.approved_at, md.applied_by, md.applied_at, md.execution_time, md.error_message, md.created_at, md.updated_at,
			e.id as env_id, e.name as env_name, e.description as env_description, e.color as env_color, e.created_by as env_created_by, e.created_at as env_created_at, e.updated_at as env_updated_at,
			db.id as db_id, db.environment_id as db_environment_id, db.name as db_name, COALESCE(db.database_type, 'postgresql') as db_database_type, db.host as db_host, db.port as db_port, db.database_name as db_database_name, COALESCE(db.file_path, '') as db_file_path, db.username as db_username, db.password as db_password, db.connection_string as db_connection_string, db.ssl_mode as db_ssl_mode, db.is_active as db_is_active, db.created_by as db_created_by, db.created_at as db_created_at, db.updated_at as db_updated_at
		FROM migration_deployments md
		LEFT JOIN environments e ON md.environment_id = e.id
		LEFT JOIN databases db ON md.database_id = db.id
		WHERE md.migration_id = $1
		ORDER BY md.created_at DESC`

	rows, err := d.Pool.Query(ctx, query, migrationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deployments []models.MigrationDeploymentWithEnvironment
	for rows.Next() {
		var deployment models.MigrationDeploymentWithEnvironment
		var database models.Database
		var databaseID *uuid.UUID

		if err := rows.Scan(
			&deployment.ID,
			&deployment.MigrationID,
			&deployment.EnvironmentID,
			&databaseID,
			&deployment.Status,
			&deployment.ApprovedBy,
			&deployment.ApprovedAt,
			&deployment.AppliedBy,
			&deployment.AppliedAt,
			&deployment.ExecutionTime,
			&deployment.ErrorMessage,
			&deployment.CreatedAt,
			&deployment.UpdatedAt,
			&deployment.Environment.ID,
			&deployment.Environment.Name,
			&deployment.Environment.Description,
			&deployment.Environment.Color,
			&deployment.Environment.CreatedBy,
			&deployment.Environment.CreatedAt,
			&deployment.Environment.UpdatedAt,
			&database.ID,
			&database.EnvironmentID,
			&database.Name,
			&database.DatabaseType,
			&database.Host,
			&database.Port,
			&database.DatabaseName,
			&database.FilePath,
			&database.Username,
			&database.Password,
			&database.ConnectionString,
			&database.SSLMode,
			&database.IsActive,
			&database.CreatedBy,
			&database.CreatedAt,
			&database.UpdatedAt,
		); err != nil {
			return nil, err
		}

		// Only set database if database_id is not null
		if databaseID != nil {
			deployment.Database = &database
			deployment.DatabaseID = databaseID
		}

		deployments = append(deployments, deployment)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return deployments, nil
}

func (d *Database) CreateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error {
	query := `INSERT INTO migration_deployments (migration_id, environment_id, database_id, status) VALUES ($1, $2, $3, $4) RETURNING id, created_at, updated_at`
	return d.Pool.QueryRow(ctx, query, deployment.MigrationID, deployment.EnvironmentID, deployment.DatabaseID, deployment.Status).Scan(
		&deployment.ID,
		&deployment.CreatedAt,
		&deployment.UpdatedAt,
	)
}

func (d *Database) UpdateMigrationDeployment(ctx context.Context, deployment *models.MigrationDeployment) error {
	query := `UPDATE migration_deployments SET status = $1, approved_by = $2, approved_at = $3, applied_by = $4, applied_at = $5, execution_time = $6, error_message = $7, updated_at = NOW() WHERE id = $8`
	result, err := d.Pool.Exec(ctx, query, deployment.Status, deployment.ApprovedBy, deployment.ApprovedAt, deployment.AppliedBy, deployment.AppliedAt, deployment.ExecutionTime, deployment.ErrorMessage, deployment.ID)
	if err != nil {
		return err
	}
	// Check if any rows were updated
	rowsAffected := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("no deployment found with ID %s", deployment.ID)
	}
	return nil
}

func (d *Database) GetDatabase(ctx context.Context, environmentID string, databaseID string) (*models.Database, error) {
	query := `SELECT id, environment_id, name, COALESCE(database_type, 'postgresql'), host, port, database_name, COALESCE(file_path, ''), username, password, connection_string, ssl_mode, is_active, created_by, created_at, updated_at FROM databases WHERE id = $1 AND environment_id = $2`

	var database models.Database
	err := d.Pool.QueryRow(ctx, query, databaseID, environmentID).Scan(
		&database.ID,
		&database.EnvironmentID,
		&database.Name,
		&database.DatabaseType,
		&database.Host,
		&database.Port,
		&database.DatabaseName,
		&database.FilePath,
		&database.Username,
		&database.Password,
		&database.ConnectionString,
		&database.SSLMode,
		&database.IsActive,
		&database.CreatedBy,
		&database.CreatedAt,
		&database.UpdatedAt,
	)
	return &database, err
}

func (d *Database) CreateDatabase(ctx context.Context, envID string, database *models.Database) error {
	query := `INSERT INTO databases (environment_id, name, database_type, host, port, database_name, file_path, username, password, connection_string, ssl_mode, is_active, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id, created_at, updated_at`
	return d.Pool.QueryRow(ctx, query,
		envID,
		database.Name,
		database.DatabaseType,
		database.Host,
		database.Port,
		database.DatabaseName,
		database.FilePath,
		database.Username,
		database.Password,
		database.ConnectionString,
		database.SSLMode,
		database.IsActive,
		database.CreatedBy,
	).Scan(&database.ID, &database.CreatedAt, &database.UpdatedAt)
}

func (d *Database) UpdateDatabase(ctx context.Context, envID string, database *models.Database) error {
	query := `UPDATE databases SET name = $2, database_type = $3, host = $4, port = $5, database_name = $6, file_path = $7, username = $8, password = $9, connection_string = $10, ssl_mode = $11, is_active = $12, updated_at = NOW() WHERE id = $1`
	_, err := d.Pool.Exec(ctx, query,
		database.ID,
		database.Name,
		database.DatabaseType,
		database.Host,
		database.Port,
		database.DatabaseName,
		database.FilePath,
		database.Username,
		database.Password,
		database.ConnectionString,
		database.SSLMode,
		database.IsActive,
	)
	return err
}

func (d *Database) DeleteDatabase(ctx context.Context, envID string, id string) error {
	query := `DELETE FROM databases WHERE id = $1`
	_, err := d.Pool.Exec(ctx, query, id)
	return err
}

func (d *Database) GetDatabasesByEnvironment(ctx context.Context, environmentID string) ([]models.Database, error) {
	query := `SELECT id, environment_id, name, COALESCE(database_type, 'postgresql'), host, port, database_name, COALESCE(file_path, ''), username, COALESCE(password, ''), connection_string, ssl_mode, is_active, created_by, created_at, updated_at FROM databases WHERE environment_id = $1 ORDER BY created_at DESC`

	rows, err := d.Pool.Query(ctx, query, environmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var databases []models.Database
	for rows.Next() {
		var database models.Database
		err := rows.Scan(
			&database.ID,
			&database.EnvironmentID,
			&database.Name,
			&database.DatabaseType,
			&database.Host,
			&database.Port,
			&database.DatabaseName,
			&database.FilePath,
			&database.Username,
			&database.Password,
			&database.ConnectionString,
			&database.SSLMode,
			&database.IsActive,
			&database.CreatedBy,
			&database.CreatedAt,
			&database.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		databases = append(databases, database)
	}

	return databases, rows.Err()
}

func (d *Database) CountEnvironments(ctx context.Context) (int, error) {
	var count int
	err := d.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM environments").Scan(&count)
	return count, err
}

func (d *Database) CountAllDatabases(ctx context.Context) (int, error) {
	var count int
	err := d.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM databases").Scan(&count)
	return count, err
}

func (d *Database) GetAllDatabases(ctx context.Context) ([]models.Database, error) {
	query := `SELECT id, environment_id, name, COALESCE(database_type, 'postgresql'), host, port, database_name, COALESCE(file_path, ''), username, connection_string, ssl_mode, is_active, created_by, created_at, updated_at FROM databases ORDER BY created_at DESC`

	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var databases []models.Database
	for rows.Next() {
		var database models.Database
		err := rows.Scan(
			&database.ID,
			&database.EnvironmentID,
			&database.Name,
			&database.DatabaseType,
			&database.Host,
			&database.Port,
			&database.DatabaseName,
			&database.FilePath,
			&database.Username,
			&database.ConnectionString,
			&database.SSLMode,
			&database.IsActive,
			&database.CreatedBy,
			&database.CreatedAt,
			&database.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		databases = append(databases, database)
	}

	return databases, rows.Err()
}

func (d *Database) GetSlackSettings(ctx context.Context) (*models.SlackSettings, error) {
	query := `SELECT id, webhook_url, enabled, notification_types, created_at, updated_at FROM slack_settings ORDER BY created_at DESC LIMIT 1`

	var settings models.SlackSettings
	err := d.Pool.QueryRow(ctx, query).Scan(
		&settings.ID,
		&settings.WebhookURL,
		&settings.Enabled,
		&settings.NotificationTypes,
		&settings.CreatedAt,
		&settings.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	return &settings, nil
}

func (d *Database) CreateSlackSettings(ctx context.Context, settings *models.SlackSettings) error {
	query := `INSERT INTO slack_settings (webhook_url, enabled, notification_types) VALUES ($1, $2, $3) RETURNING id, created_at, updated_at`
	return d.Pool.QueryRow(ctx, query, settings.WebhookURL, settings.Enabled, settings.NotificationTypes).Scan(
		&settings.ID,
		&settings.CreatedAt,
		&settings.UpdatedAt,
	)
}

func (d *Database) UpdateSlackSettings(ctx context.Context, settings *models.SlackSettings) error {
	query := `UPDATE slack_settings SET webhook_url = $1, enabled = $2, notification_types = $3, updated_at = NOW() WHERE id = $4`
	result, err := d.Pool.Exec(ctx, query, settings.WebhookURL, settings.Enabled, settings.NotificationTypes, settings.ID)
	if err != nil {
		return err
	}
	// Check if any rows were updated
	rowsAffected := result.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("no slack settings found with ID %s", settings.ID)
	}
	return nil
}

func (d *Database) GetSQLValidationRuleGroupsWithRules(ctx context.Context, databaseType *string) ([]models.SQLValidationRuleGroupWithRules, error) {
	query := `
		SELECT id, name, scope, database_type, enabled, sort_order, created_at, updated_at
		FROM sql_validation_rule_groups
		WHERE
			(scope = 'common' AND database_type IS NULL)
			OR (
				scope = 'database'
				AND $1::text IS NOT NULL
				AND database_type = $1::text
			)
		ORDER BY scope, COALESCE(database_type, ''), sort_order, name
	`

	rows, err := d.Pool.Query(ctx, query, databaseType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groups := make([]models.SQLValidationRuleGroupWithRules, 0)
	groupIndex := make(map[uuid.UUID]int)

	for rows.Next() {
		var g models.SQLValidationRuleGroupWithRules
		if err := rows.Scan(
			&g.ID,
			&g.Name,
			&g.Scope,
			&g.DatabaseType,
			&g.Enabled,
			&g.SortOrder,
			&g.CreatedAt,
			&g.UpdatedAt,
		); err != nil {
			return nil, err
		}
		g.Rules = []models.SQLValidationRule{}
		groupIndex[g.ID] = len(groups)
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(groups) == 0 {
		return groups, nil
	}

	rulesQuery := `
		SELECT id, group_id, key, enabled, severity, rule_type, config, message, created_at, updated_at
		FROM sql_validation_rules
		ORDER BY group_id, key
	`
	ruleRows, err := d.Pool.Query(ctx, rulesQuery)
	if err != nil {
		return nil, err
	}
	defer ruleRows.Close()

	for ruleRows.Next() {
		var r models.SQLValidationRule
		var configBytes []byte
		if err := ruleRows.Scan(
			&r.ID,
			&r.GroupID,
			&r.Key,
			&r.Enabled,
			&r.Severity,
			&r.RuleType,
			&configBytes,
			&r.Message,
			&r.CreatedAt,
			&r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if len(configBytes) == 0 {
			r.Config = json.RawMessage("{}")
		} else {
			r.Config = json.RawMessage(configBytes)
		}

		idx, ok := groupIndex[r.GroupID]
		if !ok {
			continue
		}
		groups[idx].Rules = append(groups[idx].Rules, r)
	}

	return groups, ruleRows.Err()
}

func (d *Database) UpdateSQLValidationRuleGroup(ctx context.Context, group *models.SQLValidationRuleGroup) error {
	return d.UpdateSQLValidationRuleGroupPartial(ctx, group.ID, &group.Name, &group.Enabled, &group.SortOrder)
}

func (d *Database) UpdateSQLValidationRule(ctx context.Context, rule *models.SQLValidationRule) error {
	return d.UpdateSQLValidationRulePartial(ctx, rule.ID, &rule.Enabled, &rule.RuleType, rule.Config, &rule.Message)
}

func (d *Database) UpdateSQLValidationRuleGroupPartial(ctx context.Context, id uuid.UUID, name *string, enabled *bool, sortOrder *int) error {
	query := `
		UPDATE sql_validation_rule_groups
		SET
			name = COALESCE($1, name),
			enabled = COALESCE($2, enabled),
			sort_order = COALESCE($3, sort_order),
			updated_at = NOW()
		WHERE id = $4
		RETURNING updated_at
	`
	var updatedAt time.Time
	if err := d.Pool.QueryRow(ctx, query, name, enabled, sortOrder, id).Scan(&updatedAt); err != nil {
		return err
	}
	return nil
}

func (d *Database) UpdateSQLValidationRulePartial(ctx context.Context, id uuid.UUID, enabled *bool, ruleType *string, config json.RawMessage, message *string) error {
	query := `
		UPDATE sql_validation_rules
		SET
			enabled = COALESCE($1, enabled),
			rule_type = COALESCE($2, rule_type),
			config = COALESCE($3::jsonb, config),
			message = COALESCE($4, message),
			updated_at = NOW()
		WHERE id = $5
		RETURNING updated_at
	`

	var updatedAt time.Time
	var configParam *json.RawMessage
	if len(config) > 0 {
		cfg := config
		configParam = &cfg
	}
	if err := d.Pool.QueryRow(ctx, query, enabled, ruleType, configParam, message, id).Scan(&updatedAt); err != nil {
		return err
	}
	return nil
}
