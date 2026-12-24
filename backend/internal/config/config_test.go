package config_test

import (
	"testing"

	"cool-practice/backend/internal/config"
)

func TestLoad(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/messenger")
	if got := config.Load().DatabaseURL; got != "postgres://localhost/messenger" {
		t.Errorf("database URL = %q", got)
	}
	t.Setenv("PORT", "")
	if got := config.Load().Port; got != "3000" {
		t.Errorf("port without PORT = %q, want 3000", got)
	}

	t.Setenv("PORT", "8080")
	if got := config.Load().Port; got != "8080" {
		t.Errorf("port = %q, want 8080", got)
	}

	t.Setenv("JWT_SECRET", "")
	if got := config.Load().JWTSecret; got != "" {
		t.Errorf("jwt secret without JWT_SECRET = %q, want empty", got)
	}

	t.Setenv("JWT_SECRET", "test-secret")
	if got := config.Load().JWTSecret; got != "test-secret" {
		t.Errorf("jwt secret = %q, want test-secret", got)
	}
}
