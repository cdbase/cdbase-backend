//go:build scripts
// +build scripts

package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	// Database connection
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://dbflow_user:dbflow_password@localhost:5432/dbflow?sslmode=disable"
	}

	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	defer db.Close()

	// Get user email and new password from command line args
	if len(os.Args) < 3 {
		fmt.Println("Usage: go run update-password.go <email> <new-password>")
		fmt.Println("Example: go run update-password.go ustugov@gmail.com mynewpassword123")
		return
	}

	email := os.Args[1]
	newPassword := os.Args[2]

	// Hash the new password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		log.Println("Failed to hash password:", err)
		db.Close()
		//nolint:gocritic // Fatal script error, immediate exit is appropriate
		os.Exit(1)
	}

	// Update password in database
	_, err = db.Exec(`
		UPDATE users SET password_hash = $1, updated_at = now() 
		WHERE email = $2
	`, string(hashedPassword), email)

	if err != nil {
		log.Fatal("Failed to update password:", err)
	}

	fmt.Printf("✅ Password updated successfully for user: %s\n", email)
	fmt.Printf("🔑 You can now login with: %s / %s\n", email, newPassword)
}
