//go:build scripts
// +build scripts

package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"

	"github.com/google/uuid"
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

	// Get user details from command line args
	if len(os.Args) < 5 {
		fmt.Println("Usage: go run create-user.go <username> <email> <password> <full_name>")
		fmt.Println("Example: go run create-user.go ustugov ustugov@gmail.com mypassword123 \"Anton Ustyugov\"")
		return
	}

	username := os.Args[1]
	email := os.Args[2]
	password := os.Args[3]
	fullName := os.Args[4]

	// Hash the password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal("Failed to hash password:", err)
	}

	// Insert user into database
	userID := uuid.New()
	_, err = db.Exec(`
		INSERT INTO users (id, username, email, password_hash, full_name, created_at, updated_at) 
		VALUES ($1, $2, $3, $4, $5, now(), now())
	`, userID, username, email, string(hashedPassword), fullName)

	if err != nil {
		log.Fatal("Failed to create user:", err)
	}

	fmt.Printf("✅ User created successfully!\n")
	fmt.Printf("📧 Email: %s\n", email)
	fmt.Printf("👤 Username: %s\n", username)
	fmt.Printf("🔑 Password: %s\n", password)
	fmt.Printf("👤 Full Name: %s\n", fullName)
	fmt.Printf("🆔 User ID: %s\n", userID)
	fmt.Printf("\nYou can now login with these credentials.\n")
}
