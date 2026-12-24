// Package handlers — HTTP-слой приложения.
package handlers

import (
	"errors"
	"log"

	"cool-practice/backend/internal/exceptions"

	"github.com/gofiber/fiber/v3"
)

// ErrorHandler приводит любую ошибку к единому формату {"error": "<текст>"}.
func ErrorHandler(c fiber.Ctx, err error) error {
	var validationError *exceptions.ValidationError
	if errors.As(err, &validationError) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": validationError.Message})
	}
	for _, group := range []struct {
		status int
		errors []error
	}{
		{401, []error{exceptions.ErrUnauthorized, exceptions.ErrInvalidCredentials}},
		{403, []error{exceptions.ErrForbidden}},
		{404, []error{exceptions.ErrUserNotFound, exceptions.ErrChatNotFound, exceptions.ErrMessageNotFound}},
		{409, []error{exceptions.ErrUsernameTaken, exceptions.ErrEmailTaken}},
	} {
		for _, known := range group.errors {
			if errors.Is(err, known) {
				return c.Status(group.status).JSON(fiber.Map{"error": known.Error()})
			}
		}
	}
	var apiErr *fiber.Error
	if errors.As(err, &apiErr) && apiErr.Code < fiber.StatusInternalServerError {
		return c.Status(apiErr.Code).JSON(fiber.Map{"error": apiErr.Message})
	}

	// Детали внутренних ошибок и паник уходят только в лог.
	log.Printf("%s %s: %v", c.Method(), c.Path(), err)
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal server error"})
}
