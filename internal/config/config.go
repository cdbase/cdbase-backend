package config

import (
	"fmt"
	"os"
)

type Config struct {
	ServerPort     string
	DatabaseURL    string
	JWTSecret      string
	Environment    string
	DbmatePath     string
	MigrationsPath string
	FrontendURL    string
	LogLevel       string
	LogFormat      string
	LicenseMode    string

	AdminEmail    string
	AdminUsername string
	AdminPassword string
	AdminFullName string

	AutoRegisterTestDB bool
	TestDBEnvironment  string
	TestDBName         string
	TestDBHost         string
	TestDBPort         string
	TestDBDatabase     string
	TestDBUsername     string
	TestDBPassword     string
}

func Load() *Config {
	return &Config{
		ServerPort:     getEnv("SERVER_PORT", "8080"),
		DatabaseURL:    getEnv("DATABASE_URL", "postgres://localhost:5432/dbflow?sslmode=disable"),
		JWTSecret:      getEnv("JWT_SECRET", "your-secret-key"),
		Environment:    getEnv("ENVIRONMENT", "development"),
		DbmatePath:     getEnv("DBMATE_PATH", "./dbmate"),
		MigrationsPath: getEnv("MIGRATIONS_PATH", "./migrations"),
		FrontendURL:    getEnv("FRONTEND_URL", "http://localhost:8081"),
		LogLevel:       getEnv("LOG_LEVEL", "info"),
		LogFormat:      getEnv("LOG_FORMAT", "json"),
		LicenseMode:    getEnv("LICENSE_MODE", "dev"),

		AdminEmail:    getEnv("ADMIN_EMAIL", ""),
		AdminUsername: getEnv("ADMIN_USERNAME", ""),
		AdminPassword: getEnv("ADMIN_PASSWORD", ""),
		AdminFullName: getEnv("ADMIN_FULL_NAME", ""),

		AutoRegisterTestDB: getEnv("AUTO_REGISTER_TEST_DB", "") == "true",
		TestDBEnvironment:  getEnv("TEST_DB_ENVIRONMENT", "development"),
		TestDBName:         getEnv("TEST_DB_NAME", "postgres-test"),
		TestDBHost:         getEnv("TEST_DB_HOST", "postgres_test"),
		TestDBPort:         getEnv("TEST_DB_PORT", "5432"),
		TestDBDatabase:     getEnv("TEST_DB_DATABASE", "dbflow_test"),
		TestDBUsername:     getEnv("TEST_DB_USERNAME", "dbflow_test_user"),
		TestDBPassword:     getEnv("TEST_DB_PASSWORD", "dbflow_test_password"),
	}
}

func (c *Config) GetServerAddr() string {
	return fmt.Sprintf(":%s", c.ServerPort)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
