package handlers

import (
	"errors"
	"strconv"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/validation"

	"github.com/gofiber/fiber/v3"
)

// ChatHandler — эндпоинты чатов (docs/BASELINE.md, «эндпоинты: чаты»).
// Маршруты регистрируются за middleware.RequireAuth: пользователь берётся
// из контекста запроса.
type ChatHandler struct {
	chats *service.ChatService
}

func NewChatHandler(chats *service.ChatService) *ChatHandler {
	if chats == nil {
		panic("chat handler requires a chat service")
	}

	return &ChatHandler{chats: chats}
}

// ListOrGet — get /chats: без параметра id — только чаты пользователя,
// с id — чат с составом участников.
func (handler *ChatHandler) ListOrGet(c fiber.Ctx) error {
	actor, err := chatActor(c)
	if err != nil {
		return err
	}

	// Ключ есть и с пустым значением: /chats?id= — запрос чата без id.
	if _, present := c.Queries()["id"]; !present {
		chats, err := handler.chats.List(c.Context(), actor.ID)
		if err != nil {
			return chatError(err)
		}
		return c.JSON(chats)
	}

	chatID, err := chatQueryID(c, "id")
	if err != nil {
		return err
	}

	chat, err := handler.chats.Get(c.Context(), chatID, actor.ID)
	if err != nil {
		return chatError(err)
	}
	return c.JSON(chat)
}

// Create — post /chats: чат вместе с участниками.
func (handler *ChatHandler) Create(c fiber.Ctx) error {
	actor, err := chatActor(c)
	if err != nil {
		return err
	}

	var request schemas.CreateChat
	if err := chatBind(c, &request); err != nil {
		return err
	}
	switch {
	case request.Type == "":
		return fiber.NewError(fiber.StatusBadRequest, "missing required field: type")
	case request.Type == "group" && request.Title == nil:
		return fiber.NewError(fiber.StatusBadRequest, "missing required field: title")
	case len(request.MemberIDs) == 0:
		return fiber.NewError(fiber.StatusBadRequest, "missing required field: member_ids")
	}
	if request.Title != nil {
		if err := validation.ChatTitle(*request.Title); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, err.Error())
		}
	}

	chat, created, err := handler.chats.Create(c.Context(), actor, request)
	if err != nil {
		return chatError(err)
	}
	if created {
		return c.Status(fiber.StatusCreated).JSON(chat)
	}
	return c.JSON(chat)
}

// Update — patch /chats?id=x: смена названия.
func (handler *ChatHandler) Update(c fiber.Ctx) error {
	actor, chatID, err := chatTarget(c, "id")
	if err != nil {
		return err
	}

	var request schemas.UpdateChat
	if err := chatBind(c, &request); err != nil {
		return err
	}
	if request.Title == nil {
		return fiber.NewError(fiber.StatusBadRequest, "missing required field: title")
	}
	if err := validation.ChatTitle(*request.Title); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}

	chat, err := handler.chats.UpdateTitle(c.Context(), actor, chatID, *request.Title)
	if err != nil {
		return chatError(err)
	}
	return c.JSON(chat)
}

// Delete — delete /chats?id=x: чат вместе с участниками и сообщениями.
func (handler *ChatHandler) Delete(c fiber.Ctx) error {
	actor, chatID, err := chatTarget(c, "id")
	if err != nil {
		return err
	}

	if err := handler.chats.Delete(c.Context(), actor, chatID); err != nil {
		return chatError(err)
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}

// AddMember — post /chats/members.
func (handler *ChatHandler) AddMember(c fiber.Ctx) error {
	actor, err := chatActor(c)
	if err != nil {
		return err
	}

	var request schemas.AddChatMember
	if err := chatBind(c, &request); err != nil {
		return err
	}
	switch {
	case request.ChatID == 0:
		return fiber.NewError(fiber.StatusBadRequest, "missing required field: chat_id")
	case request.UserID == 0:
		return fiber.NewError(fiber.StatusBadRequest, "missing required field: user_id")
	}

	if err := handler.chats.AddMember(c.Context(), actor, request.ChatID, request.UserID); err != nil {
		return chatError(err)
	}
	return c.JSON(request)
}

// RemoveMember — delete /chats/members?chat_id&user_id.
func (handler *ChatHandler) RemoveMember(c fiber.Ctx) error {
	actor, chatID, err := chatTarget(c, "chat_id")
	if err != nil {
		return err
	}
	userID, err := chatQueryID(c, "user_id")
	if err != nil {
		return err
	}

	if err := handler.chats.RemoveMember(c.Context(), actor, chatID, userID); err != nil {
		return chatError(err)
	}
	return c.JSON(fiber.Map{"status": "removed"})
}

// chatError переводит известные ошибки сервиса в ответы с текстом ошибки;
// остальные уходят в ErrorHandler как внутренние.
func chatError(err error) error {
	var status int
	switch {
	case errors.Is(err, exceptions.ErrForbidden):
		status = fiber.StatusForbidden
	case errors.Is(err, exceptions.ErrChatNotFound), errors.Is(err, exceptions.ErrUserNotFound):
		status = fiber.StatusNotFound
	case errors.Is(err, exceptions.ErrInvalidChatType),
		errors.Is(err, exceptions.ErrMissingMemberIDs),
		errors.Is(err, exceptions.ErrPrivateChatMembers),
		errors.Is(err, exceptions.ErrOwnerCannotLeave):
		status = fiber.StatusBadRequest
	default:
		return err
	}
	return fiber.NewError(status, err.Error())
}

// chatTarget читает пользователя из контекста и обязательный параметр запроса.
func chatTarget(c fiber.Ctx, param string) (models.AuthUser, int64, error) {
	actor, err := chatActor(c)
	if err != nil {
		return models.AuthUser{}, 0, err
	}

	id, err := chatQueryID(c, param)
	return actor, id, err
}

// chatActor — пользователь, которого положил в контекст middleware.RequireAuth.
func chatActor(c fiber.Ctx) (models.AuthUser, error) {
	actor, ok := middleware.GetCurrentUser(c)
	if !ok {
		return models.AuthUser{}, fiber.NewError(fiber.StatusUnauthorized, "unauthorized")
	}

	return actor, nil
}

// chatQueryID читает обязательный числовой параметр запроса.
func chatQueryID(c fiber.Ctx, param string) (int64, error) {
	value := c.Query(param)
	if value == "" {
		return 0, fiber.NewError(fiber.StatusBadRequest, "missing required parameter: "+param)
	}

	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fiber.NewError(fiber.StatusBadRequest, "invalid parameter: "+param)
	}
	return id, nil
}

// chatBind читает JSON-тело запроса.
func chatBind(c fiber.Ctx, out any) error {
	if err := c.Bind().Body(out); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	return nil
}
