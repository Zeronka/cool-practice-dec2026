package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"cool-practice/backend/internal/seed"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return errors.New("cannot connect to database")
	}
	if err := seed.Run(ctx, db); err != nil {
		return err
	}
	fmt.Printf("%-14s %-16s %s\n", "Username", "Password", "Role")
	for _, account := range seed.Accounts() {
		role := "user"
		if account.Privileges == 1 {
			role = "admin"
		}
		fmt.Printf("%-14s %-16s %s\n", account.Username, account.Password, role)
	}
	return nil
}
