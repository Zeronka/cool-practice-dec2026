package handlers

import (
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/token"

	"github.com/gofiber/fiber/v3"
)

type UserHandler struct {
	users *service.UserService
}

func NewUserHandler(users *service.UserService) *UserHandler {
	return &UserHandler{users: users}
}

func userResponse(user models.User, showEmail bool) schemas.UserResponse {
	response := schemas.UserResponse{
		ID: user.ID, Username: user.Username, Privileges: user.Privileges,
	}
	if showEmail {
		response.Email = &user.Email
	}
	return response
}

func (handler *UserHandler) Create(c fiber.Ctx) error {
	var input schemas.CreateUser
	if err := readJSON(c, &input); err != nil {
		return err
	}
	actor, _ := middleware.GetCurrentUser(c)
	user, err := handler.users.Create(c.Context(), input, actor)
	if err != nil {
		return err
	}
	response := userResponse(user, true)
	response.RegisteredAt = &user.RegisteredAt
	return c.Status(fiber.StatusCreated).JSON(response)
}

func (handler *UserHandler) Login(c fiber.Ctx) error {
	var input schemas.LoginUser
	if err := readJSON(c, &input); err != nil {
		return err
	}
	user, signed, err := handler.users.Login(c.Context(), input)
	if err != nil {
		return err
	}
	return c.JSON(schemas.LoginResponse{
		Token: signed, ExpiresIn: token.ExpiresIn, User: userResponse(user, true),
	})
}

func (handler *UserHandler) Get(c fiber.Ctx) error {
	actor, _ := middleware.GetCurrentUser(c)
	if c.Request().URI().QueryArgs().Has("id") {
		userID, err := queryID(c, "id")
		if err != nil {
			return err
		}
		user, err := handler.users.GetByID(c.Context(), userID)
		if err != nil {
			return err
		}
		return c.JSON(userResponse(user, actor.ID == user.ID || actor.Privileges == 1))
	}

	users, err := handler.users.GetAll(c.Context())
	if err != nil {
		return err
	}
	response := make([]schemas.UserResponse, 0, len(users))
	for _, user := range users {
		response = append(response, userResponse(user, actor.Privileges == 1))
	}
	return c.JSON(response)
}

func (handler *UserHandler) Update(c fiber.Ctx) error {
	userID, err := queryID(c, "id")
	if err != nil {
		return err
	}
	var input schemas.UpdateUser
	if err := readJSON(c, &input); err != nil {
		return err
	}
	actor, _ := middleware.GetCurrentUser(c)
	user, err := handler.users.Update(c.Context(), userID, input, actor)
	if err != nil {
		return err
	}
	response := userResponse(user, true)
	if input.Password != nil && actor.ID == user.ID {
		response.Token, err = handler.users.IssueToken(user)
		if err != nil {
			return err
		}
		response.PasswordVersion = &user.PasswordVersion
	}
	return c.JSON(response)
}

func (handler *UserHandler) Delete(c fiber.Ctx) error {
	userID, err := queryID(c, "id")
	if err != nil {
		return err
	}
	actor, _ := middleware.GetCurrentUser(c)
	if err := handler.users.Delete(c.Context(), userID, actor); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}
