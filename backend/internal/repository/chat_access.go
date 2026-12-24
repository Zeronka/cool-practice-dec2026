package repository

import (
	"context"
	"errors"

	"cool-practice/backend/internal/exceptions"

	"github.com/jackc/pgx/v5"
)

type ChatReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func CheckChatAccess(ctx context.Context, db ChatReader, chatID, userID int64) error {
	query := `
		SELECT EXISTS (
			SELECT 1 FROM chat_members m WHERE m.chat_id = c.id AND m.user_id = $2
		)
		FROM chats c WHERE c.id = $1
	`
	var member bool
	err := db.QueryRow(ctx, query, chatID, userID).Scan(&member)
	if errors.Is(err, pgx.ErrNoRows) {
		return exceptions.ErrChatNotFound
	}
	if err != nil {
		return err
	}
	if !member {
		return exceptions.ErrForbidden
	}
	return nil
}
