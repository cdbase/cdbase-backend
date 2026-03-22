package bootstrap

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type AdminConfig struct {
	Email    string
	Username string
	Password string
	FullName string
}

type TestDBConfig struct {
	Enabled         bool
	EnvironmentName string
	Name            string
	Host            string
	Port            int
	Database        string
	Username        string
	Password        string
}

func EnsureFirstAdmin(ctx context.Context, pool *pgxpool.Pool, cfg AdminConfig) error {
	if strings.TrimSpace(cfg.Email) == "" || strings.TrimSpace(cfg.Username) == "" || strings.TrimSpace(cfg.Password) == "" {
		return nil
	}

	var userCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM users").Scan(&userCount); err != nil {
		return err
	}
	if userCount > 0 {
		return nil
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(cfg.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	userID := uuid.New()
	now := time.Now()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	_, err = tx.Exec(ctx, `
		INSERT INTO users (id, username, email, password_hash, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)
	`, userID, cfg.Username, cfg.Email, string(hashedPassword), now)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO user_roles (user_id, role, created_at)
		VALUES ($1, 'admin', $2)
	`, userID, now)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func EnsureTestDatabaseRegistered(ctx context.Context, pool *pgxpool.Pool, encryptionKey []byte, cfg TestDBConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if strings.TrimSpace(cfg.EnvironmentName) == "" || strings.TrimSpace(cfg.Name) == "" {
		return nil
	}

	var envID uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM environments WHERE name = $1", cfg.EnvironmentName).Scan(&envID); err != nil {
		return err
	}

	var existingID uuid.UUID
	err := pool.QueryRow(ctx, "SELECT id FROM databases WHERE environment_id = $1 AND name = $2", envID, cfg.Name).Scan(&existingID)
	if err == nil {
		return nil
	}

	encryptedPassword, err := encryptPassword(encryptionKey, cfg.Password)
	if err != nil {
		return err
	}

	hasDatabaseType, err := hasColumn(ctx, pool, "databases", "database_type")
	if err != nil {
		return err
	}

	if hasDatabaseType {
		_, err = pool.Exec(ctx, `
			INSERT INTO databases (
				environment_id,
				name,
				database_type,
				host,
				port,
				database_name,
				file_path,
				username,
				password,
				connection_string,
				ssl_mode,
				is_active,
				created_by
			) VALUES ($1,$2,'postgresql',$3,$4,$5,'',$6,$7,NULL,'disable',true,NULL)
		`, envID, cfg.Name, cfg.Host, cfg.Port, cfg.Database, cfg.Username, encryptedPassword)
		return err
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO databases (
			environment_id,
			name,
			host,
			port,
			database_name,
			username,
			password,
			connection_string,
			ssl_mode,
			is_active,
			created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,NULL,'disable',true,NULL)
	`, envID, cfg.Name, cfg.Host, cfg.Port, cfg.Database, cfg.Username, encryptedPassword)
	return err
}

func ParseTestDBPort(port string) (int, error) {
	if strings.TrimSpace(port) == "" {
		return 5432, nil
	}
	p, err := strconv.Atoi(port)
	if err != nil {
		return 0, err
	}
	if p < 1 || p > 65535 {
		return 0, fmt.Errorf("invalid port: %d", p)
	}
	return p, nil
}

func encryptPassword(key []byte, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(key) != 32 {
		return "", fmt.Errorf("encryption key must be exactly 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

func hasColumn(ctx context.Context, pool *pgxpool.Pool, table string, column string) (bool, error) {
	var exists bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = 'public'
			AND table_name = $1
			AND column_name = $2
		)
	`, table, column).Scan(&exists)
	return exists, err
}
