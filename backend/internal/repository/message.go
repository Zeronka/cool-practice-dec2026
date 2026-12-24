package repository

import (
	"context"
	"errors"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const messageColumns = "id, chat_id, user_id, sent_at, edited_at, text"

type MessageRepository struct {
	db *pgxpool.Pool
}

func NewMessageRepository(db *pgxpool.Pool) *MessageRepository {
	return &MessageRepository{db: db}
}

func scanMessage(row pgx.Row) (models.Message, error) {
	var message models.Message
	err := row.Scan(
		&message.ID,
		&message.ChatID,
		&message.UserID,
		&message.SentAt,
		&message.EditedAt,
		&message.Text,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Message{}, exceptions.ErrMessageNotFound
	}
	return message, err
}

func (repository *MessageRepository) CheckAccess(ctx context.Context, chatID, userID int64) error {
	return CheckChatAccess(ctx, repository.db, chatID, userID)
}

func (repository *MessageRepository) GetByID(ctx context.Context, messageID int64) (models.Message, error) {
	query := "SELECT " + messageColumns + " FROM messages WHERE id = $1"
	return scanMessage(repository.db.QueryRow(ctx, query, messageID))
}

func (repository *MessageRepository) GetHistory(ctx context.Context, chatID, userID, limit int64, before *int64) ([]models.Message, error) {
	query := `
		SELECT * FROM (
			SELECT ` + messageColumns + ` FROM messages m
			WHERE m.chat_id = $1 AND ($4::bigint IS NULL OR m.id < $4)
			AND EXISTS (SELECT 1 FROM chat_members WHERE chat_id = $1 AND user_id = $2)
			ORDER BY m.id DESC LIMIT $3
		) recent ORDER BY id ASC
	`
	rows, err := repository.db.Query(ctx, query, chatID, userID, limit, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := make([]models.Message, 0)
	for rows.Next() {
		message, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

func (repository *MessageRepository) Create(ctx context.Context, chatID, userID int64, text string) (models.Message, error) {
	query := `
		INSERT INTO messages (chat_id, user_id, text)
		SELECT chat_id, user_id, $3 FROM chat_members
		WHERE chat_id = $1 AND user_id = $2
		RETURNING ` + messageColumns
	message, err := scanMessage(repository.db.QueryRow(ctx, query, chatID, userID, text))
	if errors.Is(err, exceptions.ErrMessageNotFound) {
		return models.Message{}, exceptions.ErrForbidden
	}
	return message, err
}

func (repository *MessageRepository) Update(ctx context.Context, messageID, userID int64, admin bool, text string) (models.Message, error) {
	query := `
		UPDATE messages m SET text = $4, edited_at = clock_timestamp()
		WHERE m.id = $1 AND (m.user_id = $2 OR $3)
		AND EXISTS (SELECT 1 FROM chat_members WHERE chat_id = m.chat_id AND user_id = $2)
		RETURNING ` + messageColumns
	message, err := scanMessage(repository.db.QueryRow(ctx, query, messageID, userID, admin, text))
	if errors.Is(err, exceptions.ErrMessageNotFound) {
		return models.Message{}, exceptions.ErrForbidden
	}
	return message, err
}

func (repository *MessageRepository) Delete(ctx context.Context, messageID, userID int64, admin bool) error {
	query := `
		DELETE FROM messages m WHERE m.id = $1 AND (m.user_id = $2 OR $3)
		AND EXISTS (SELECT 1 FROM chat_members WHERE chat_id = m.chat_id AND user_id = $2)
	`
	result, err := repository.db.Exec(ctx, query, messageID, userID, admin)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return exceptions.ErrForbidden
	}
	return nil
}
