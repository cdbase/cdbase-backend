package services

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"db-flow-backend/internal/config"
	"db-flow-backend/internal/models"
	"db-flow-backend/internal/utils"

	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres" // PostgreSQL driver
)

type DbmateService struct {
	config *config.Config
	mu     sync.Mutex // For simple locking, can be replaced with distributed locks
}

type DbmateResult struct {
	Success       bool
	Output        string
	Error         string
	ExecutionTime time.Duration
	Migrations    []dbmate.Migration
}

func NewDbmateService(cfg *config.Config) *DbmateService {
	return &DbmateService{
		config: cfg,
	}
}

func (s *DbmateService) createDbmateInstance(database *models.Database) (*dbmate.DB, error) {
	// Build secure database URL
	dbURL := s.buildDatabaseURL(database)

	// Parse URL
	u, err := url.Parse(dbURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse database URL: %w", err)
	}

	// Create dbmate instance
	db := dbmate.New(u)

	// Set migrations directory
	db.MigrationsDir = []string{s.config.MigrationsPath}

	return db, nil
}

func (s *DbmateService) ApplyMigration(migration *models.Migration, environment *models.Environment, database *models.Database) (*DbmateResult, error) {
	// Lock to prevent concurrent migrations to same environment
	s.mu.Lock()
	defer s.mu.Unlock()

	startTime := time.Now()

	// Create dbmate instance
	db, err := s.createDbmateInstance(database)
	if err != nil {
		return nil, fmt.Errorf("failed to create dbmate instance: %w", err)
	}

	// Create migration content in memory (no temp files needed)
	migrationContent := migration.SQL

	log.Printf("Migration debug - ID: %s, Name: %s, Version: %s", migration.ID, migration.Name, migration.Version)
	log.Printf("Migration debug - SQL content preview: %.100s...", migrationContent)

	// For library mode, we need to create the migration file in the migrations directory
	// This is still more secure than temp files since it's in a controlled directory
	migrationFileName := fmt.Sprintf("%s_%s.sql", migration.Version, strings.ReplaceAll(strings.ToLower(migration.Name), " ", "_"))

	log.Printf("Migration debug - Generated filename: %s", migrationFileName)

	// Create migration file
	err = s.createMigrationFile(migrationFileName, migrationContent)
	if err != nil {
		return nil, fmt.Errorf("failed to create migration file: %w", err)
	}

	// Ensure schema is initialized before applying migrations
	err = db.CreateAndMigrate()
	executionTime := time.Since(startTime)

	result := &DbmateResult{
		ExecutionTime: executionTime,
		Output:        "Migration applied successfully",
	}

	if err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Output = fmt.Sprintf("Migration failed: %v", err)
	} else {
		result.Success = true

		// Get migration status after applying
		migrations, err := db.FindMigrations()
		if err == nil {
			result.Migrations = migrations
		}
	}

	return result, nil
}

func (s *DbmateService) RollbackMigration(migration *models.Migration, environment *models.Environment, database *models.Database) (*DbmateResult, error) {
	// Lock to prevent concurrent operations
	s.mu.Lock()
	defer s.mu.Unlock()

	startTime := time.Now()

	// Create dbmate instance
	db, err := s.createDbmateInstance(database)
	if err != nil {
		return nil, fmt.Errorf("failed to create dbmate instance: %w", err)
	}

	// Rollback last migration
	err = db.Rollback()
	executionTime := time.Since(startTime)

	result := &DbmateResult{
		ExecutionTime: executionTime,
		Output:        "Migration rolled back successfully",
	}

	if err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Output = ""
	} else {
		result.Success = true

		// Get migration status after rollback
		migrations, err := db.FindMigrations()
		if err == nil {
			result.Migrations = migrations
		}
	}

	return result, nil
}

func (s *DbmateService) GetMigrationStatus(database *models.Database) (*DbmateResult, error) {
	// Create dbmate instance
	db, err := s.createDbmateInstance(database)
	if err != nil {
		return nil, fmt.Errorf("failed to create dbmate instance: %w", err)
	}

	// Find all migrations
	migrations, err := db.FindMigrations()

	result := &DbmateResult{
		ExecutionTime: 0,
		Output:        fmt.Sprintf("Found %d migrations", len(migrations)),
		Migrations:    migrations,
	}

	if err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Output = ""
	} else {
		result.Success = true

		// Build detailed status output
		var output strings.Builder
		output.WriteString("Migration Status:\n")
		for _, migration := range migrations {
			status := "pending"
			if migration.Applied {
				status = "applied"
			}
			fmt.Fprintf(&output, "  %s: %s (%s)\n", migration.Version, migration.FileName, status)
		}
		result.Output = output.String()
	}

	return result, nil
}

func (s *DbmateService) ValidateMigration(migration *models.Migration) (*DbmateResult, error) {
	result := &DbmateResult{
		Success: true,
		Output:  "Migration syntax appears valid",
	}

	// Enhanced SQL validation
	lines := strings.Split(migration.SQL, "\n")
	for i, line := range lines {
		line = strings.ToLower(strings.TrimSpace(line))

		// Skip comments and empty lines
		if strings.HasPrefix(line, "--") || line == "" {
			continue
		}

		// Check for dangerous operations
		if strings.Contains(line, "drop database") {
			result.Success = false
			result.Error = fmt.Sprintf("Dangerous operation detected at line %d: DROP DATABASE", i+1)
			break
		}

		if strings.Contains(line, "truncate") && !strings.Contains(line, "-- allow truncate") {
			result.Success = false
			result.Error = fmt.Sprintf("Potentially dangerous operation detected at line %d: TRUNCATE (use -- allow truncate comment to override)", i+1)
			break
		}

		if strings.Contains(line, "delete from") && !strings.Contains(line, "where") && !strings.Contains(line, "-- allow delete without where") {
			result.Success = false
			result.Error = fmt.Sprintf("Dangerous DELETE without WHERE clause detected at line %d (use -- allow delete without where comment to override)", i+1)
			break
		}

		// Check for transaction handling
		if strings.Contains(line, "begin") || strings.Contains(line, "commit") || strings.Contains(line, "rollback") {
			result.Success = false
			result.Error = fmt.Sprintf("Manual transaction control detected at line %d - dbmate handles transactions automatically", i+1)
			break
		}
	}

	return result, nil
}

func (s *DbmateService) createMigrationFile(filename, content string) error {
	// Clean migrations directory first to avoid leftover files
	if err := s.cleanMigrationsDirectory(); err != nil {
		return fmt.Errorf("failed to clean migrations directory: %w", err)
	}

	// Ensure migrations directory exists
	if err := os.MkdirAll(s.config.MigrationsPath, 0755); err != nil {
		return err
	}

	// Create migration content with proper dbmate format
	// Check if migration contains non-transactional SQL that requires transaction:false
	transactionDirective := "transaction:true"
	if strings.Contains(strings.ToUpper(content), "CREATE DATABASE") ||
		strings.Contains(strings.ToUpper(content), "DROP DATABASE") ||
		strings.Contains(strings.ToUpper(content), "ALTER DATABASE") ||
		strings.Contains(strings.ToUpper(content), "CREATE INDEX CONCURRENTLY") {
		transactionDirective = "transaction:false"
	}

	migrationContent := fmt.Sprintf("-- migrate:up %s\n%s\n\n-- migrate:down\n-- Add rollback SQL here\n", transactionDirective, content)

	// Write migration file (overwrite if exists to handle re-applications)
	fullPath := fmt.Sprintf("%s/%s", s.config.MigrationsPath, filename)
	file, err := os.OpenFile(fullPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	if _, err := file.WriteString(migrationContent); err != nil {
		return err
	}

	return nil
}

func (s *DbmateService) cleanMigrationsDirectory() error {
	// Read all files in migrations directory
	files, err := os.ReadDir(s.config.MigrationsPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Directory doesn't exist, nothing to clean
			return nil
		}
		return err
	}

	// Remove all .sql files
	for _, file := range files {
		if strings.HasSuffix(file.Name(), ".sql") {
			fullPath := fmt.Sprintf("%s/%s", s.config.MigrationsPath, file.Name())
			if err := os.Remove(fullPath); err != nil {
				log.Printf("Warning: failed to remove old migration file %s: %v", file.Name(), err)
			} else {
				log.Printf("Cleaned up old migration file: %s", file.Name())
			}
		}
	}

	return nil
}

func (s *DbmateService) buildDatabaseURL(database *models.Database) string {
	// Use the utility function for consistency across the application
	return utils.BuildDatabaseURL(database)
}

// Additional helper methods for better control
func (s *DbmateService) GetPendingMigrations(database *models.Database) ([]dbmate.Migration, error) {
	db, err := s.createDbmateInstance(database)
	if err != nil {
		return nil, err
	}

	return db.FindMigrations()
}

func (s *DbmateService) TestDatabaseConnection(database *models.Database) error {
	db, err := s.createDbmateInstance(database)
	if err != nil {
		return err
	}

	// Test connection by trying to get the current database URL
	// dbmate doesn't expose a direct DB() method, so we test by calling a safe command
	_, err = db.FindMigrations()
	return err
}
