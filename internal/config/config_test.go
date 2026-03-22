package config

import (
	"os"
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	// Unset all env vars to test defaults
	for _, key := range []string{"SERVER_PORT", "DATABASE_URL", "JWT_SECRET", "ENVIRONMENT", "DBMATE_PATH", "MIGRATIONS_PATH", "FRONTEND_URL", "LOG_LEVEL", "LOG_FORMAT"} {
		os.Unsetenv(key)
	}

	cfg := Load()

	if cfg.ServerPort != "8080" {
		t.Errorf("ServerPort = %q, want %q", cfg.ServerPort, "8080")
	}
	if cfg.Environment != "development" {
		t.Errorf("Environment = %q, want %q", cfg.Environment, "development")
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
	if cfg.LogFormat != "json" {
		t.Errorf("LogFormat = %q, want %q", cfg.LogFormat, "json")
	}
}

func TestLoad_FromEnv(t *testing.T) {
	os.Setenv("SERVER_PORT", "9090")
	os.Setenv("ENVIRONMENT", "production")
	defer os.Unsetenv("SERVER_PORT")
	defer os.Unsetenv("ENVIRONMENT")

	cfg := Load()

	if cfg.ServerPort != "9090" {
		t.Errorf("ServerPort = %q, want %q", cfg.ServerPort, "9090")
	}
	if cfg.Environment != "production" {
		t.Errorf("Environment = %q, want %q", cfg.Environment, "production")
	}
}

func TestGetServerAddr(t *testing.T) {
	cfg := &Config{ServerPort: "3000"}
	got := cfg.GetServerAddr()
	want := ":3000"
	if got != want {
		t.Errorf("GetServerAddr() = %q, want %q", got, want)
	}
}
