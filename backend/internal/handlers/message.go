package handlers

import (
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/service"

	"github.com/gofiber/fiber/v3"
)

type MessageHandler struct {
	messages *service.MessageService
}

func NewMessageHandler(messages *service.MessageService) *MessageHandler {
	return &MessageHandler{messages: messages}
}

func (handler *MessageHandler) GetHistory(c fiber.Ctx) error {
	chatID, err := queryID(c, "chat_id")
	if err != nil {
		return err
	}
	limit := int64(150)
	if c.Request().URI().QueryArgs().Has("limit") {
		limit, err = queryID(c, "limit")
		if err != nil {
			return err
		}
	}
	var before *int64
	if c.Request().URI().QueryArgs().Has("before") {
		id, err := queryID(c, "before")
		if err != nil {
			return err
		}
		before = &id
	}
	actor, _ := middleware.GetCurrentUser(c)
	messages, err := handler.messages.GetHistory(c.Context(), actor, chatID, limit, before)
	if err != nil {
		return err
	}
	return c.JSON(messages)
}

func (handler *MessageHandler) Create(c fiber.Ctx) error {
	var input schemas.CreateMessage
	if err := readJSON(c, &input); err != nil {
		return err
	}
	actor, _ := middleware.GetCurrentUser(c)
	message, err := handler.messages.Create(c.Context(), input, actor)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(message)
}

func (handler *MessageHandler) Update(c fiber.Ctx) error {
	messageID, err := queryID(c, "id")
	if err != nil {
		return err
	}
	var input schemas.UpdateMessage
	if err := readJSON(c, &input); err != nil {
		return err
	}
	actor, _ := middleware.GetCurrentUser(c)
	message, err := handler.messages.Update(c.Context(), messageID, input, actor)
	if err != nil {
		return err
	}
	return c.JSON(message)
}

func (handler *MessageHandler) Delete(c fiber.Ctx) error {
	messageID, err := queryID(c, "id")
	if err != nil {
		return err
	}
	actor, _ := middleware.GetCurrentUser(c)
	if err := handler.messages.Delete(c.Context(), messageID, actor); err != nil {
		return err
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}
