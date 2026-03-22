package utils

import (
	"db-flow-backend/internal/models"
	"testing"
)

func TestBuildDatabaseURL_PostgreSQL(t *testing.T) {
	db := &models.Database{
		DatabaseType: "postgresql",
		Username:     "admin",
		Password:     "secret",
		Host:         "localhost",
		Port:         5432,
		DatabaseName: "mydb",
		SSLMode:      "disable",
	}
	got := BuildDatabaseURL(db)
	want := "postgresql://admin:secret@localhost:5432/mydb?sslmode=disable"
	if got != want {
		t.Errorf("PostgreSQL URL = %q, want %q", got, want)
	}
}

func TestBuildDatabaseURL_PostgreSQLDefault(t *testing.T) {
	db := &models.Database{
		DatabaseType: "unknown_type",
		Username:     "u",
		Password:     "p",
		Host:         "db.example.com",
		Port:         5433,
		DatabaseName: "test",
		SSLMode:      "require",
	}
	got := BuildDatabaseURL(db)
	want := "postgresql://u:p@db.example.com:5433/test?sslmode=require"
	if got != want {
		t.Errorf("Default URL = %q, want %q", got, want)
	}
}

func TestBuildDatabaseURL_MySQL(t *testing.T) {
	db := &models.Database{
		DatabaseType: "mysql",
		Username:     "root",
		Password:     "pass",
		Host:         "127.0.0.1",
		Port:         3306,
		DatabaseName: "app",
	}
	got := BuildDatabaseURL(db)
	want := "mysql://root:pass@127.0.0.1:3306/app"
	if got != want {
		t.Errorf("MySQL URL = %q, want %q", got, want)
	}
}

func TestBuildDatabaseURL_ClickHouse(t *testing.T) {
	db := &models.Database{
		DatabaseType: "clickhouse",
		Username:     "default",
		Password:     "ch",
		Host:         "ch-host",
		Port:         9000,
		DatabaseName: "analytics",
	}
	got := BuildDatabaseURL(db)
	want := "clickhouse://default:ch@ch-host:9000/analytics"
	if got != want {
		t.Errorf("ClickHouse URL = %q, want %q", got, want)
	}
}

func TestBuildDatabaseURL_SQLite(t *testing.T) {
	db := &models.Database{
		DatabaseType: "sqlite",
		FilePath:     "/tmp/test.db",
	}
	got := BuildDatabaseURL(db)
	want := "sqlite:///tmp/test.db"
	if got != want {
		t.Errorf("SQLite URL = %q, want %q", got, want)
	}
}

func TestBuildDatabaseURL_SQLiteEmpty(t *testing.T) {
	db := &models.Database{
		DatabaseType: "sqlite",
		FilePath:     "",
	}
	got := BuildDatabaseURL(db)
	if got != "" {
		t.Errorf("SQLite empty path = %q, want empty", got)
	}
}
