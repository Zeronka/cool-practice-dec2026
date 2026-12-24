package repository

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CleanupPrivateChats вызывается после удаления membership в той же транзакции.
func CleanupPrivateChats(ctx context.Context, tx pgx.Tx, chatIDs []int64) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM chats c
		WHERE c.id = ANY($1::bigint[]) AND c.type = 'private'
		AND (SELECT count(*) FROM chat_members m WHERE m.chat_id = c.id) < 2
	`, chatIDs)
	return err
}
