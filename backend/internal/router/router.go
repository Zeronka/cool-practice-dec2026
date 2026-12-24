// Package router собирает HTTP-приложение и регистрирует маршруты.
package router

import (
	"cool-practice/backend/internal/handlers"
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/repository"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/token"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New создаёт приложение: единый формат ошибок и группа /api/v1.
func New() *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.ErrorHandler})
	// Паника обработчика становится ошибкой; её стек печатается в stderr.
	app.Use(recover.New(recover.Config{EnableStackTrace: true}))

	health := func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	}
	app.Get("/health", health)
	app.Get("/api/v1/health", health)

	return app
}

func RegisterAPI(app *fiber.App, db *pgxpool.Pool, tokens *token.Manager) {
	users := repository.NewUserRepository(db)
	auth := service.NewAuthService(tokens, users)
	chats := service.NewChatService(repository.NewChatRepository(db))
	userHandler := handlers.NewUserHandler(service.NewUserService(users, tokens))
	chatHandler := handlers.NewChatHandler(chats)
	messageHandler := handlers.NewMessageHandler(service.NewMessageService(repository.NewMessageRepository(db), chats))

	api := app.Group("/api/v1")
	api.Post("/users", middleware.OptionalAuth(auth), userHandler.Create)
	api.Post("/auth/login", userHandler.Login)

	api.Use(middleware.RequireAuth(auth))
	api.Get("/users", userHandler.Get)
	api.Patch("/users", userHandler.Update)
	api.Delete("/users", userHandler.Delete)
	api.Get("/chats", chatHandler.ListOrGet)
	api.Post("/chats", chatHandler.Create)
	api.Patch("/chats", chatHandler.Update)
	api.Delete("/chats", chatHandler.Delete)
	api.Post("/chats/members", chatHandler.AddMember)
	api.Delete("/chats/members", chatHandler.RemoveMember)
	api.Get("/messages", messageHandler.GetHistory)
	api.Post("/messages", messageHandler.Create)
	api.Patch("/messages", messageHandler.Update)
	api.Delete("/messages", messageHandler.Delete)
}
