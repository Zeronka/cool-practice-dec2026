package middleware

import (
	"context"
	"errors"
	"strings"
	"time"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/service"

	"github.com/gofiber/fiber/v3"
)

type currentUserKey struct{}

func OptionalAuth(authService *service.AuthService) fiber.Handler {
	requireAuth := RequireAuth(authService)
	return func(c fiber.Ctx) error {
		if c.Get(fiber.HeaderAuthorization) == "" {
			return c.Next()
		}
		return requireAuth(c)
	}
}

func GetCurrentUser(c fiber.Ctx) (models.AuthUser, bool) {
	user, ok := c.Locals(currentUserKey{}).(models.AuthUser)
	return user, ok
}

func RequireAuth(authService *service.AuthService) fiber.Handler {
	if authService == nil {
		panic("auth middleware requires an auth service")
	}

	return func(c fiber.Ctx) error {
		authorization := strings.Fields(c.Get(fiber.HeaderAuthorization))
		if len(authorization) != 2 || !strings.EqualFold(authorization[0], "Bearer") {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
		}

		token := authorization[1]
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()

		user, err := authService.GetCurrentUser(ctx, token)
		if errors.Is(err, exceptions.ErrUnauthorized) {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
		}
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal server error"})
		}

		c.Locals(currentUserKey{}, user)
		return c.Next()
	}
}
