package utils

import (
	"db-flow-backend/internal/models"
	"fmt"
)

// BuildDatabaseURL creates a database connection string based on the database type
// This function is used by both handlers and dbmate service for consistency
func BuildDatabaseURL(database *models.Database) string {
	// Always construct connection string from individual fields
	// This ensures SSL mode is always respected and eliminates override issues

	// Use the encrypted password from database (needs to be decrypted by the caller)
	// The password should be decrypted in the database handler before calling this function
	password := database.Password // This should be the decrypted password

	// Build connection string based on database type
	var connStr string

	switch database.DatabaseType {
	case "sqlite":
		// SQLite uses file path, not connection string parameters
		if database.FilePath == "" {
			return ""
		}
		connStr = fmt.Sprintf("sqlite://%s", database.FilePath)

	case "mysql":
		// MySQL connection string: mysql://username:password@host:port/database
		connStr = fmt.Sprintf("mysql://%s:%s@%s:%d/%s",
			database.Username,
			password,
			database.Host,
			database.Port,
			database.DatabaseName,
		)

	case "clickhouse":
		// ClickHouse connection string: clickhouse://username:password@host:port/database
		connStr = fmt.Sprintf("clickhouse://%s:%s@%s:%d/%s",
			database.Username,
			password,
			database.Host,
			database.Port,
			database.DatabaseName,
		)

	case "postgresql":
		fallthrough
	default:
		// PostgreSQL connection string with SSL mode
		connStr = fmt.Sprintf("postgresql://%s:%s@%s:%d/%s?sslmode=%s",
			database.Username,
			password,
			database.Host,
			database.Port,
			database.DatabaseName,
			database.SSLMode,
		)
	}

	return connStr
}
