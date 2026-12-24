package service

import (
	"context"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/schemas"
)

type ChatRepository interface {
	GetForUser(ctx context.Context, chatID, userID int64) (models.Chat, bool, error)
	Members(ctx context.Context, chatID int64) ([]models.ChatMember, error)
	ListByUser(ctx context.Context, userID int64) ([]models.ChatListItem, error)
	Create(ctx context.Context, chat models.Chat, memberIDs []int64) (models.Chat, bool, error)
	UpdateTitle(ctx context.Context, chatID int64, title string) (models.Chat, error)
	Delete(ctx context.Context, chatID int64) error
	AddMember(ctx context.Context, chatID, userID int64) error
	RemoveMember(ctx context.Context, chatID, userID int64) error
}

type ChatService struct {
	chats ChatRepository
}

func NewChatService(chats ChatRepository) *ChatService {
	if chats == nil {
		panic("chat service requires a chat repository")
	}

	return &ChatService{chats: chats}
}

// RequireMember — хелпер доступа к чату для всех чат-эндпоинтов: чата нет —
// ErrChatNotFound, пользователь не участник — ErrForbidden. Возвращает чат,
// чтобы вызывающий мог проверить на нём права.
func (service *ChatService) RequireMember(ctx context.Context, chatID, userID int64) (models.Chat, error) {
	chat, member, err := service.chats.GetForUser(ctx, chatID, userID)
	if err != nil {
		return models.Chat{}, err
	}
	if !member {
		return models.Chat{}, exceptions.ErrForbidden
	}

	return chat, nil
}

// List возвращает только чаты пользователя.
func (service *ChatService) List(ctx context.Context, userID int64) ([]models.ChatListItem, error) {
	return service.chats.ListByUser(ctx, userID)
}

// Get возвращает чат с составом участников.
func (service *ChatService) Get(ctx context.Context, chatID, userID int64) (models.ChatWithMembers, error) {
	chat, err := service.RequireMember(ctx, chatID, userID)
	if err != nil {
		return models.ChatWithMembers{}, err
	}

	members, err := service.chats.Members(ctx, chatID)
	if err != nil {
		return models.ChatWithMembers{}, err
	}

	return models.ChatWithMembers{Chat: chat, Members: members}, nil
}

// Create создаёт чат. created равен false, когда личный диалог с этой парой
// уже существовал, — тогда возвращён он.
func (service *ChatService) Create(ctx context.Context, actor models.AuthUser, request schemas.CreateChat) (models.Chat, bool, error) {
	if request.Type != "private" && request.Type != "group" {
		return models.Chat{}, false, exceptions.ErrInvalidChatType
	}

	memberIDs := chatMemberIDs(request.MemberIDs, actor.ID)
	switch request.Type {
	case "private":
		if len(memberIDs) != 1 {
			return models.Chat{}, false, exceptions.ErrPrivateChatMembers
		}
	case "group":
		if len(memberIDs) == 0 {
			return models.Chat{}, false, exceptions.ErrMissingMemberIDs
		}
	}

	return service.chats.Create(ctx, models.Chat{Type: request.Type, Title: request.Title, OwnerID: actor.ID}, memberIDs)
}

// UpdateTitle меняет название чата.
func (service *ChatService) UpdateTitle(ctx context.Context, actor models.AuthUser, chatID int64, title string) (models.Chat, error) {
	chat, err := service.RequireMember(ctx, chatID, actor.ID)
	if err != nil {
		return models.Chat{}, err
	}
	if !canManageChat(chat, actor) {
		return models.Chat{}, exceptions.ErrForbidden
	}

	return service.chats.UpdateTitle(ctx, chatID, title)
}

// Delete удаляет чат вместе с участниками и сообщениями: владелец — свой,
// админ — любой, в том числе тот, где сам не состоит.
func (service *ChatService) Delete(ctx context.Context, actor models.AuthUser, chatID int64) error {
	if actor.Privileges != 1 {
		chat, err := service.RequireMember(ctx, chatID, actor.ID)
		if err != nil {
			return err
		}
		if chat.OwnerID != actor.ID {
			return exceptions.ErrForbidden
		}
	}

	return service.chats.Delete(ctx, chatID)
}

// AddMember добавляет участника; добавить может любой участник чата.
func (service *ChatService) AddMember(ctx context.Context, actor models.AuthUser, chatID, userID int64) error {
	chat, err := service.RequireMember(ctx, chatID, actor.ID)
	if err != nil {
		return err
	}
	if chat.Type == "private" {
		return exceptions.ErrPrivateChatMembers
	}

	return service.chats.AddMember(ctx, chatID, userID)
}

// RemoveMember удаляет участника. Выйти может любой участник, убрать чужого —
// только владелец или админ; владелец не покидает свою группу.
func (service *ChatService) RemoveMember(ctx context.Context, actor models.AuthUser, chatID, userID int64) error {
	chat, err := service.RequireMember(ctx, chatID, actor.ID)
	if err != nil {
		return err
	}

	if userID != actor.ID && !canManageChat(chat, actor) {
		return exceptions.ErrForbidden
	}
	// В том числе руками админа: иначе owner_id укажет на того, кто в чате
	// уже не состоит.
	if chat.Type == "group" && chat.OwnerID == userID {
		return exceptions.ErrOwnerCannotLeave
	}

	return service.chats.RemoveMember(ctx, chatID, userID)
}

// canManageChat — менять название и убирать чужих могут только владелец
// или админ.
func canManageChat(chat models.Chat, actor models.AuthUser) bool {
	return chat.OwnerID == actor.ID || actor.Privileges == 1
}

// chatMemberIDs убирает из member_ids создателя и дубликаты: иначе вставка
// строк в chat_members нарушит первичный ключ.
func chatMemberIDs(ids []int64, ownerID int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	memberIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != ownerID && !seen[id] {
			seen[id] = true
			memberIDs = append(memberIDs, id)
		}
	}

	return memberIDs
}
