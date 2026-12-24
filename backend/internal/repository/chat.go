package repository

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ChatRepository struct {
	db *pgxpool.Pool
}

func NewChatRepository(db *pgxpool.Pool) *ChatRepository {
	return &ChatRepository{db: db}
}

// chatColumns — колонки chats в порядке сканирования в models.Chat.
const chatColumns = `c.id, c.title, c.created_at, c.type, c.owner_id`

// GetForUser возвращает чат и флаг участия в нём пользователя — данные для
// хелпера доступа service.ChatService.RequireMember.
func (repository *ChatRepository) GetForUser(ctx context.Context, chatID, userID int64) (models.Chat, bool, error) {
	query := `
		SELECT ` + chatColumns + `,
		       EXISTS (SELECT 1 FROM chat_members m WHERE m.chat_id = c.id AND m.user_id = $2)
		FROM chats c
		WHERE c.id = $1
	`

	var chat models.Chat
	var member bool
	err := repository.db.QueryRow(ctx, query, chatID, userID).Scan(
		&chat.ID,
		&chat.Title,
		&chat.CreatedAt,
		&chat.Type,
		&chat.OwnerID,
		&member,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Chat{}, false, exceptions.ErrChatNotFound
	}
	if err != nil {
		return models.Chat{}, false, fmt.Errorf("get chat for user: %w", err)
	}

	return chat, member, nil
}

// Members возвращает состав чата в короткой форме.
func (repository *ChatRepository) Members(ctx context.Context, chatID int64) ([]models.ChatMember, error) {
	byChat, err := repository.membersByChat(ctx, []int64{chatID})
	if err != nil {
		return nil, err
	}
	return byChat[chatID], nil
}

// membersByChat собирает состав нескольких чатов одним запросом.
func (repository *ChatRepository) membersByChat(ctx context.Context, chatIDs []int64) (map[int64][]models.ChatMember, error) {
	query := `
		SELECT m.chat_id, u.id, u.username, u.privileges
		FROM chat_members m
		JOIN users u ON u.id = m.user_id
		WHERE m.chat_id = ANY($1)
		ORDER BY u.id
	`

	rows, err := repository.db.Query(ctx, query, chatIDs)
	if err != nil {
		return nil, fmt.Errorf("list chat members: %w", err)
	}
	defer rows.Close()

	byChat := make(map[int64][]models.ChatMember)
	for rows.Next() {
		var chatID int64
		var member models.ChatMember
		if err := rows.Scan(&chatID, &member.ID, &member.Username, &member.Privileges); err != nil {
			return nil, fmt.Errorf("scan chat member: %w", err)
		}
		byChat[chatID] = append(byChat[chatID], member)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list chat members: %w", err)
	}

	return byChat, nil
}

// ListByUser возвращает только чаты пользователя: с более свежим последним
// сообщением сверху, без сообщений — в конце по дате создания.
func (repository *ChatRepository) ListByUser(ctx context.Context, userID int64) ([]models.ChatListItem, error) {
	// Не заменять на «последнее сообщение по чату» через LATERAL LIMIT 1:
	// планер идёт назад по первичному ключу с фильтром по chat_id и для чата
	// без свежих сообщений перебирает весь индекс.
	query := `
		SELECT ` + chatColumns + `
		FROM chats c
		JOIN chat_members m ON m.chat_id = c.id
		LEFT JOIN messages msg ON msg.chat_id = c.id
		WHERE m.user_id = $1
		GROUP BY c.id
		ORDER BY MAX(msg.id) DESC NULLS LAST, c.created_at DESC, c.id DESC
	`

	rows, err := repository.db.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list user chats: %w", err)
	}
	defer rows.Close()

	chats := make([]models.ChatListItem, 0)
	for rows.Next() {
		var chat models.ChatListItem
		if err := rows.Scan(&chat.ID, &chat.Title, &chat.CreatedAt, &chat.Type, &chat.OwnerID); err != nil {
			return nil, fmt.Errorf("scan user chat: %w", err)
		}
		chats = append(chats, chat)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list user chats: %w", err)
	}
	if len(chats) == 0 {
		return chats, nil
	}

	chatIDs := make([]int64, len(chats))
	for i, chat := range chats {
		chatIDs[i] = chat.ID
	}
	members, err := repository.membersByChat(ctx, chatIDs)
	if err != nil {
		return nil, err
	}
	lastMessages, err := repository.lastMessages(ctx, chatIDs)
	if err != nil {
		return nil, err
	}
	for i := range chats {
		chats[i].Members = members[chats[i].ID]
		chats[i].LastMessage = lastMessages[chats[i].ID]
	}

	return chats, nil
}

// lastMessages возвращает последнее сообщение каждого чата.
func (repository *ChatRepository) lastMessages(ctx context.Context, chatIDs []int64) (map[int64]*models.Message, error) {
	query := `
		SELECT DISTINCT ON (chat_id) chat_id, id, user_id, sent_at, edited_at, text
		FROM messages
		WHERE chat_id = ANY($1)
		ORDER BY chat_id, id DESC
	`

	rows, err := repository.db.Query(ctx, query, chatIDs)
	if err != nil {
		return nil, fmt.Errorf("get last messages: %w", err)
	}
	defer rows.Close()

	lastMessages := make(map[int64]*models.Message)
	for rows.Next() {
		var message models.Message
		if err := rows.Scan(&message.ChatID, &message.ID, &message.UserID, &message.SentAt, &message.EditedAt, &message.Text); err != nil {
			return nil, fmt.Errorf("scan last message: %w", err)
		}
		lastMessages[message.ChatID] = &message
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get last messages: %w", err)
	}

	return lastMessages, nil
}

// Create создаёт чат вместе с участниками в одной транзакции. Для private
// диалог с этой парой мог уже существовать — тогда возвращается он,
// и created равен false. В memberIDs нет создателя и дубликатов.
func (repository *ChatRepository) Create(ctx context.Context, chat models.Chat, memberIDs []int64) (models.Chat, bool, error) {
	tx, err := repository.db.Begin(ctx)
	if err != nil {
		return models.Chat{}, false, fmt.Errorf("begin create chat: %w", err)
	}
	defer tx.Rollback(ctx)

	// Строки пользователей блокируются в порядке id: одновременные запросы
	// на личный диалог ждут друг друга и не создают два чата. NO KEY UPDATE
	// не задерживает чужие вставки со ссылкой на этих юзеров (FK берёт KEY SHARE).
	userIDs := append([]int64{chat.OwnerID}, memberIDs...)
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, userIDs)
	if err != nil {
		return models.Chat{}, false, fmt.Errorf("lock chat users: %w", err)
	}
	var found int
	for rows.Next() {
		found++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return models.Chat{}, false, fmt.Errorf("lock chat users: %w", err)
	}
	if found != len(userIDs) {
		return models.Chat{}, false, exceptions.ErrUserNotFound
	}

	if chat.Type == "private" {
		existing, err := scanChat(tx.QueryRow(ctx, `
			SELECT `+chatColumns+`
			FROM chats c
			WHERE c.type = 'private'
			  AND EXISTS (SELECT 1 FROM chat_members m WHERE m.chat_id = c.id AND m.user_id = $1)
			  AND EXISTS (SELECT 1 FROM chat_members m WHERE m.chat_id = c.id AND m.user_id = $2)
		`, userIDs[0], userIDs[1]))
		if err == nil {
			return existing, false, nil
		}
		if !errors.Is(err, exceptions.ErrChatNotFound) {
			return models.Chat{}, false, err
		}
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO chats (title, type, owner_id)
		VALUES ($1, $2, $3)
		RETURNING id, created_at
	`, chat.Title, chat.Type, chat.OwnerID).Scan(&chat.ID, &chat.CreatedAt)
	if err != nil {
		return models.Chat{}, false, fmt.Errorf("insert chat: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO chat_members (chat_id, user_id)
		SELECT $1, unnest($2::bigint[])
	`, chat.ID, userIDs); err != nil {
		return models.Chat{}, false, fmt.Errorf("insert chat members: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return models.Chat{}, false, fmt.Errorf("commit create chat: %w", err)
	}

	return chat, true, nil
}

// UpdateTitle меняет название и возвращает чат.
func (repository *ChatRepository) UpdateTitle(ctx context.Context, chatID int64, title string) (models.Chat, error) {
	chat, err := scanChat(repository.db.QueryRow(ctx, `
		UPDATE chats c SET title = $2 WHERE c.id = $1
		RETURNING `+chatColumns, chatID, title))
	if err != nil {
		return models.Chat{}, fmt.Errorf("update chat title: %w", err)
	}

	return chat, nil
}

// Delete удаляет чат; его участники и сообщения удаляются каскадом (FK в миграции).
func (repository *ChatRepository) Delete(ctx context.Context, chatID int64) error {
	tag, err := repository.db.Exec(ctx, `DELETE FROM chats WHERE id = $1`, chatID)
	if err != nil {
		return fmt.Errorf("delete chat: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return exceptions.ErrChatNotFound
	}

	return nil
}

// AddMember добавляет участника; если он уже в чате, ничего не происходит.
func (repository *ChatRepository) AddMember(ctx context.Context, chatID, userID int64) error {
	_, err := repository.db.Exec(ctx, `
		INSERT INTO chat_members (chat_id, user_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`, chatID, userID)
	if isChatForeignKeyViolation(err, "chat_members_user_id_fkey") {
		return exceptions.ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("add chat member: %w", err)
	}

	return nil
}

// RemoveMember удаляет участника и выполняет «общее правило чистки»:
// private-чат, в котором осталось меньше двух участников, удаляется целиком.
func (repository *ChatRepository) RemoveMember(ctx context.Context, chatID, userID int64) error {
	tx, err := repository.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin remove chat member: %w", err)
	}
	defer tx.Rollback(ctx)

	// Чат блокируется до удаления: одновременный выход двух участников
	// личного диалога не превращается в взаимную блокировку на каскаде.
	var locked int
	err = tx.QueryRow(ctx, `SELECT 1 FROM chats WHERE id = $1 FOR UPDATE`, chatID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return exceptions.ErrChatNotFound
	}
	if err != nil {
		return fmt.Errorf("lock chat: %w", err)
	}

	tag, err := tx.Exec(ctx, `DELETE FROM chat_members WHERE chat_id = $1 AND user_id = $2`, chatID, userID)
	if err != nil {
		return fmt.Errorf("delete chat member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return exceptions.ErrUserNotFound
	}

	if err := CleanupPrivateChats(ctx, tx, []int64{chatID}); err != nil {
		return fmt.Errorf("delete abandoned private chats: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit remove chat member: %w", err)
	}

	return nil
}

// scanChat читает одну строку chats; отсутствие строки — ErrChatNotFound.
func scanChat(row pgx.Row) (models.Chat, error) {
	var chat models.Chat
	err := row.Scan(&chat.ID, &chat.Title, &chat.CreatedAt, &chat.Type, &chat.OwnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Chat{}, exceptions.ErrChatNotFound
	}
	if err != nil {
		return models.Chat{}, fmt.Errorf("scan chat: %w", err)
	}

	return chat, nil
}

// isChatForeignKeyViolation отличает нарушение внешнего ключа от прочих
// ошибок БД.
func isChatForeignKeyViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == constraint
}
