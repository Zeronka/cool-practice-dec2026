package main

import (
	"context"
	"errors"
	"log"
	"time"

	"cool-practice/backend/internal/config"
	"cool-practice/backend/internal/router"
	"cool-practice/backend/internal/token"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	tokens, err := token.New([]byte(cfg.JWTSecret))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return errors.New("cannot connect to database")
	}
	app := router.New()
	router.RegisterAPI(app, db, tokens)
	return app.Listen(":" + cfg.Port)
}
