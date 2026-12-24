package integration_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/repository"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/service"

	"github.com/gofiber/fiber/v3"
)

func TestAuthUsesCurrentDatabaseUser(t *testing.T) {
	pool := newTestDatabase(t)
	createDatabaseUser(t, pool, 11, "member")

	const id int64 = 11
	verifier := fixedVerifier{schemas.TokenClaims{ID: id, Username: "member", Privileges: 1, PasswordVersion: 1}}
	users := repository.NewUserRepository(pool)
	authService := service.NewAuthService(verifier, users)
	app := fiber.New()
	app.Get("/protected", middleware.RequireAuth(authService), func(c fiber.Ctx) error {
		user, ok := middleware.GetCurrentUser(c)
		if !ok || user.Privileges != 0 {
			return c.SendStatus(500)
		}
		return c.SendStatus(200)
	})
	check := func(want int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/protected", nil)
		req.Header.Set("Authorization", "Bearer verified-by-jwt-module")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("status = %d, want %d", res.StatusCode, want)
		}
	}
	check(200)
	execSQL(t, pool, `UPDATE users SET password_version = password_version + 1 WHERE id = 11`)
	check(401)
	execSQL(t, pool, `UPDATE users SET password_version = 1 WHERE id = 11`)
	check(200)
	execSQL(t, pool, `DELETE FROM users WHERE id = 11`)
	check(401)
}

// Здесь проверяется обновление данных пользователя между запросами.
type fixedVerifier struct{ claims schemas.TokenClaims }

func (v fixedVerifier) Verify(context.Context, string) (schemas.TokenClaims, error) {
	return v.claims, nil
}
