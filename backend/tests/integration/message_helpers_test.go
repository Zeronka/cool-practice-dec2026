package integration_test

import (
	"testing"

	"cool-practice/backend/internal/models"
)

func (client *testClient) authenticatedUser(t *testing.T) testUser {
	t.Helper()
	user := client.createUser(t, "", 0)
	user.Token = client.login(t, user, testPassword)
	return user
}

// Чаты готовятся в БД, чтобы тесты сообщений не зависели от HTTP-операций чатов.
func (client *testClient) createChat(t *testing.T, owner testUser, members ...testUser) int64 {
	t.Helper()
	var chatID int64
	err := client.db.QueryRow(t.Context(), `
		INSERT INTO chats (title, type, owner_id)
		VALUES ('integration chat', 'group', $1) RETURNING id
	`, owner.ID).Scan(&chatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range append([]testUser{owner}, members...) {
		execSQL(t, client.db, `
			INSERT INTO chat_members (chat_id, user_id) VALUES ($1, $2)
			ON CONFLICT DO NOTHING
		`, chatID, member.ID)
	}
	return chatID
}

func (client *testClient) sendMessage(t *testing.T, user testUser, chatID int64, text string) models.Message {
	t.Helper()
	data := client.request(t, "POST", "/messages", user.Token, map[string]any{
		"chat_id": chatID,
		"text":    text,
	}, 201)
	message := readJSON[models.Message](t, data)
	if message.ID <= 0 || message.ChatID != chatID || message.UserID != user.ID {
		t.Fatal("created message has incorrect identifiers")
	}
	if message.Text != text || message.SentAt.IsZero() || message.EditedAt != nil {
		t.Fatal("created message has incorrect text or timestamps")
	}
	return message
}
