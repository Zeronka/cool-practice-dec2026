package service

import (
	"context"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/repository"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/validation"
)

type MessageService struct {
	messages *repository.MessageRepository
	chats    *ChatService
}

func NewMessageService(messages *repository.MessageRepository, chats *ChatService) *MessageService {
	return &MessageService{messages: messages, chats: chats}
}

func (service *MessageService) GetHistory(ctx context.Context, actor models.AuthUser, chatID, limit int64, before *int64) ([]models.Message, error) {
	if _, err := service.chats.RequireMember(ctx, chatID, actor.ID); err != nil {
		return nil, err
	}
	return service.messages.GetHistory(ctx, chatID, actor.ID, limit, before)
}

func validateMessageText(text *string) error {
	if err := required(text, "text"); err != nil {
		return err
	}
	if err := validation.MessageText(*text); err != nil {
		return exceptions.Invalid(err.Error())
	}
	return nil
}

func (service *MessageService) Create(ctx context.Context, input schemas.CreateMessage, actor models.AuthUser) (models.Message, error) {
	if input.ChatID == nil {
		return models.Message{}, exceptions.Invalid("missing required field: chat_id")
	}
	if *input.ChatID <= 0 {
		return models.Message{}, exceptions.Invalid("chat_id must be a positive integer")
	}
	if err := validateMessageText(input.Text); err != nil {
		return models.Message{}, err
	}
	if _, err := service.chats.RequireMember(ctx, *input.ChatID, actor.ID); err != nil {
		return models.Message{}, err
	}
	return service.messages.Create(ctx, *input.ChatID, actor.ID, *input.Text)
}

func (service *MessageService) checkEditAccess(ctx context.Context, messageID int64, actor models.AuthUser) error {
	message, err := service.messages.GetByID(ctx, messageID)
	if err != nil {
		return err
	}
	if _, err := service.chats.RequireMember(ctx, message.ChatID, actor.ID); err != nil {
		return err
	}
	if message.UserID != actor.ID && actor.Privileges != 1 {
		return exceptions.ErrForbidden
	}
	return nil
}

func (service *MessageService) Update(ctx context.Context, messageID int64, input schemas.UpdateMessage, actor models.AuthUser) (models.Message, error) {
	if err := validateMessageText(input.Text); err != nil {
		return models.Message{}, err
	}
	if err := service.checkEditAccess(ctx, messageID, actor); err != nil {
		return models.Message{}, err
	}
	return service.messages.Update(ctx, messageID, actor.ID, actor.Privileges == 1, *input.Text)
}

func (service *MessageService) Delete(ctx context.Context, messageID int64, actor models.AuthUser) error {
	if err := service.checkEditAccess(ctx, messageID, actor); err != nil {
		return err
	}
	return service.messages.Delete(ctx, messageID, actor.ID, actor.Privileges == 1)
}
