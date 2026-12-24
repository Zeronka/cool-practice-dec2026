package seed

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/password"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Run(ctx context.Context, db *pgxpool.Pool) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(621226023)"); err != nil {
		return err
	}

	users := make(map[string]int64)
	memberIDs := make([]int64, 0, len(Accounts()))
	for _, account := range Accounts() {
		id, err := ensureUser(ctx, tx, account)
		if err != nil {
			return err
		}
		users[account.Username] = id
		memberIDs = append(memberIDs, id)
	}

	groupID, err := ensureGroup(ctx, tx, users["demo_admin"])
	if err != nil {
		return err
	}
	if err := addMembers(ctx, tx, groupID, memberIDs); err != nil {
		return err
	}
	privateID, err := ensurePrivate(ctx, tx, users["demo_ivan"], users["demo_masha"])
	if err != nil {
		return err
	}

	messages := []struct {
		chatID   int64
		username string
		text     string
	}{
		{groupID, "demo_admin", "Добро пожаловать в учебный чат!"},
		{groupID, "demo_ivan", "Привет! Проверяем сообщения."},
		{groupID, "demo_masha", "Всё работает."},
		{privateID, "demo_ivan", "Привет, Маша!"},
		{privateID, "demo_masha", "Привет, Иван!"},
	}
	for _, message := range messages {
		if err := ensureMessage(ctx, tx, message.chatID, users[message.username], message.text); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func ensureUser(ctx context.Context, tx pgx.Tx, account Account) (int64, error) {
	var id int64
	var hash, email string
	var privileges int
	err := tx.QueryRow(ctx, `
		SELECT id, password, email, privileges FROM users WHERE username = $1
	`, account.Username).Scan(&id, &hash, &email, &privileges)
	if err == nil {
		if email != account.Username+"@example.test" || privileges != account.Privileges || !password.Matches(hash, account.Password) {
			return 0, fmt.Errorf("demo username %q is already used by another account", account.Username)
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}

	hash, err = password.Hash(account.Password)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, password, email, privileges)
		VALUES ($1, $2, $3, $4) RETURNING id
	`, account.Username, hash, account.Username+"@example.test", account.Privileges).Scan(&id)
	return id, err
}

func ensureGroup(ctx context.Context, tx pgx.Tx, ownerID int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		SELECT id FROM chats
		WHERE type = 'group' AND owner_id = $1 AND title = 'Учебная группа'
		ORDER BY id LIMIT 1 FOR UPDATE
	`, ownerID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO chats (title, type, owner_id)
		VALUES ('Учебная группа', 'group', $1) RETURNING id
	`, ownerID).Scan(&id)
	return id, err
}

func ensurePrivate(ctx context.Context, tx pgx.Tx, firstUserID, secondUserID int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		SELECT c.id FROM chats c
		JOIN chat_members a ON a.chat_id = c.id AND a.user_id = $1
		JOIN chat_members b ON b.chat_id = c.id AND b.user_id = $2
		WHERE c.type = 'private'
		AND (SELECT count(*) FROM chat_members WHERE chat_id = c.id) = 2
		ORDER BY c.id LIMIT 1 FOR UPDATE OF c
	`, firstUserID, secondUserID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	if firstUserID == secondUserID {
		return 0, errors.New("private chat requires two different users")
	}
	err = tx.QueryRow(ctx, `INSERT INTO chats (type, owner_id) VALUES ('private', $1) RETURNING id`, firstUserID).Scan(&id)
	if err != nil {
		return 0, err
	}
	if err := addMembers(ctx, tx, id, []int64{firstUserID, secondUserID}); err != nil {
		return 0, err
	}
	return id, nil
}

func addMembers(ctx context.Context, tx pgx.Tx, chatID int64, userIDs []int64) error {
	for _, userID := range userIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO chat_members (chat_id, user_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING
		`, chatID, userID); err != nil {
			return err
		}
	}
	return nil
}

func ensureMessage(ctx context.Context, tx pgx.Tx, chatID, userID int64, text string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO messages (chat_id, user_id, text)
		SELECT $1::bigint, $2::bigint, $3::text
		WHERE NOT EXISTS (
			SELECT 1 FROM messages WHERE chat_id = $1 AND user_id = $2 AND text = $3
		)
	`, chatID, userID, text)
	return err
}
