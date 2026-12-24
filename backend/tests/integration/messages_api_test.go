package integration_test

import (
	"fmt"
	"strings"
	"testing"

	"cool-practice/backend/internal/models"

	"github.com/jackc/pgx/v5"
)

func TestMessageCreate(t *testing.T) {
	client := newTestClient(t)
	author := client.authenticatedUser(t)
	other := client.authenticatedUser(t)
	chatID := client.createChat(t, author, other)

	data := client.request(t, "POST", "/messages", author.Token, map[string]any{
		"chat_id": chatID,
		"text":    "Привет!",
		"user_id": other.ID,
	}, 201)
	message := readJSON[models.Message](t, data)
	if message.UserID != author.ID || message.ChatID != chatID || message.Text != "Привет!" {
		t.Fatal("sender must come from the token, not from the request body")
	}
	fields := readJSON[map[string]any](t, data)
	for _, key := range []string{"id", "chat_id", "user_id", "sent_at", "edited_at", "text"} {
		if _, present := fields[key]; !present {
			t.Fatalf("message must include %s", key)
		}
	}
	if message.SentAt.IsZero() || fields["edited_at"] != nil {
		t.Fatal("new message must have sent_at and edited_at=null")
	}

	history := readJSON[[]models.Message](t, client.request(t, "GET", fmt.Sprintf("/messages?chat_id=%d", chatID), other.Token, nil, 200))
	if len(history) != 1 || history[0].ID != message.ID {
		t.Fatal("another chat member must see the sent message")
	}
}

func TestMessageHistoryPagination(t *testing.T) {
	client := newTestClient(t)
	user := client.authenticatedUser(t)
	chatID := client.createChat(t, user)
	otherChatID := client.createChat(t, user)
	execSQL(t, client.db, `
		INSERT INTO messages (chat_id, user_id, text)
		SELECT $1, $2, 'message ' || number FROM generate_series(1, 160) number
	`, chatID, user.ID)
	client.sendMessage(t, user, otherChatID, "другой чат")
	rows, err := client.db.Query(t.Context(), "SELECT id FROM messages WHERE chat_id=$1 ORDER BY id", chatID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}

	path := fmt.Sprintf("/messages?chat_id=%d", chatID)
	history := readJSON[[]models.Message](t, client.request(t, "GET", path, user.Token, nil, 200))
	if len(history) != 150 || history[0].ID != ids[10] || history[149].ID != ids[159] {
		t.Fatal("default history must contain the last 150 messages")
	}
	for index, message := range history {
		if message.ChatID != chatID || (index > 0 && message.ID <= history[index-1].ID) {
			t.Fatal("history must be limited to the requested chat and sorted oldest first")
		}
	}
	page := readJSON[[]models.Message](t, client.request(t, "GET", path+"&limit=5", user.Token, nil, 200))
	if len(page) != 5 || page[0].ID != ids[155] || page[4].ID != ids[159] {
		t.Fatal("limit must select the most recent messages")
	}
	older := readJSON[[]models.Message](t, client.request(t, "GET", fmt.Sprintf("%s&before=%d&limit=20", path, ids[10]), user.Token, nil, 200))
	if len(older) != 10 || older[0].ID != ids[0] || older[9].ID != ids[9] {
		t.Fatal("before must return only messages with smaller ids")
	}
	empty := readJSON[[]models.Message](t, client.request(t, "GET", fmt.Sprintf("%s&before=%d", path, ids[0]), user.Token, nil, 200))
	if empty == nil || len(empty) != 0 {
		t.Fatal("empty history must be a JSON array")
	}
}

func TestMessageAccess(t *testing.T) {
	client := newTestClient(t)
	author := client.authenticatedUser(t)
	outsider := client.authenticatedUser(t)
	admin := client.createAdmin(t)
	chatID := client.createChat(t, author)
	message := client.sendMessage(t, author, chatID, "только для участников")

	for _, user := range []testUser{outsider, admin} {
		client.expectError(t, "GET", fmt.Sprintf("/messages?chat_id=%d", chatID), user.Token, nil, 403, "forbidden")
		client.expectError(t, "POST", "/messages", user.Token, map[string]any{
			"chat_id": chatID,
			"text":    "закрытый чат",
		}, 403, "forbidden")
		client.expectError(t, "PATCH", fmt.Sprintf("/messages?id=%d", message.ID), user.Token, map[string]any{
			"text": "изменено",
		}, 403, "forbidden")
		client.expectError(t, "DELETE", fmt.Sprintf("/messages?id=%d", message.ID), user.Token, nil, 403, "forbidden")
	}
	client.expectError(t, "GET", "/messages?chat_id=9223372036854775807", author.Token, nil, 404, "chat not found")
	client.expectError(t, "POST", "/messages", author.Token, map[string]any{
		"chat_id": int64(9223372036854775807),
		"text":    "нет чата",
	}, 404, "chat not found")

	execSQL(t, client.db, "DELETE FROM chat_members WHERE chat_id=$1 AND user_id=$2", chatID, author.ID)
	client.expectError(t, "PATCH", fmt.Sprintf("/messages?id=%d", message.ID), author.Token, map[string]any{
		"text": "после выхода",
	}, 403, "forbidden")
	client.expectError(t, "DELETE", fmt.Sprintf("/messages?id=%d", message.ID), author.Token, nil, 403, "forbidden")
}

func TestMessageEditAndDelete(t *testing.T) {
	client := newTestClient(t)
	author := client.authenticatedUser(t)
	other := client.authenticatedUser(t)
	admin := client.createAdmin(t)
	chatID := client.createChat(t, author, other, admin)
	message := client.sendMessage(t, author, chatID, "первый текст")
	path := fmt.Sprintf("/messages?id=%d", message.ID)

	client.expectError(t, "PATCH", path, other.Token, map[string]any{"text": "чужое"}, 403, "forbidden")
	client.expectError(t, "DELETE", path, other.Token, nil, 403, "forbidden")
	for _, user := range []testUser{author, admin} {
		data := client.request(t, "PATCH", path, user.Token, map[string]any{
			"text":    "исправлено",
			"user_id": other.ID,
			"chat_id": int64(9223372036854775807),
		}, 200)
		edited := readJSON[models.Message](t, data)
		if edited.ID != message.ID || edited.ChatID != chatID || edited.UserID != author.ID {
			t.Fatal("editing must preserve message identity, chat and author")
		}
		if edited.EditedAt == nil || edited.EditedAt.Before(edited.SentAt) || edited.Text != "исправлено" {
			t.Fatal("editing must update text and edited_at")
		}
	}
	historyPath := fmt.Sprintf("/messages?chat_id=%d", chatID)
	history := readJSON[[]models.Message](t, client.request(t, "GET", historyPath, other.Token, nil, 200))
	if len(history) != 1 || history[0].Text != "исправлено" || history[0].EditedAt == nil {
		t.Fatal("polling history must expose edited messages")
	}
	deleted := readJSON[map[string]string](t, client.request(t, "DELETE", path, admin.Token, nil, 200))
	if deleted["status"] != "deleted" {
		t.Fatal("admin deletion must return status=deleted")
	}
	history = readJSON[[]models.Message](t, client.request(t, "GET", historyPath, other.Token, nil, 200))
	if len(history) != 0 {
		t.Fatal("deleted messages must disappear from polling history")
	}
	client.expectError(t, "DELETE", path, author.Token, nil, 404, "message not found")
	client.expectError(t, "PATCH", path, author.Token, map[string]any{"text": "удалено"}, 404, "message not found")

	own := client.sendMessage(t, other, chatID, "своё сообщение")
	client.request(t, "DELETE", fmt.Sprintf("/messages?id=%d", own.ID), other.Token, nil, 200)
}

func TestMessageValidation(t *testing.T) {
	client := newTestClient(t)
	user := client.authenticatedUser(t)
	chatID := client.createChat(t, user)
	for _, body := range []any{
		map[string]any{"text": "нет чата"},
		map[string]any{"chat_id": chatID},
		map[string]any{"chat_id": chatID, "text": ""},
		map[string]any{"chat_id": chatID, "text": strings.Repeat("я", 4001)},
		map[string]any{"chat_id": 0, "text": "неверный id"},
		map[string]any{"chat_id": "invalid", "text": "неверный тип"},
		nil,
		[]string{"не объект"},
	} {
		client.expectError(t, "POST", "/messages", user.Token, body, 400, "")
	}
	base := fmt.Sprintf("/messages?chat_id=%d", chatID)
	for _, path := range []string{
		"/messages", "/messages?chat_id=", "/messages?chat_id=0", "/messages?chat_id=abc",
		base + "&limit=0", base + "&limit=-1", base + "&limit=abc", base + "&before=0", base + "&before=", base + "&before=abc",
	} {
		client.expectError(t, "GET", path, user.Token, nil, 400, "")
	}
	message := client.sendMessage(t, user, chatID, strings.Repeat("я", 4000))
	path := fmt.Sprintf("/messages?id=%d", message.ID)
	for _, body := range []any{map[string]any{}, map[string]any{"text": ""}, map[string]any{"text": strings.Repeat("я", 4001)}} {
		client.expectError(t, "PATCH", path, user.Token, body, 400, "")
	}
	client.expectError(t, "PATCH", "/messages", user.Token, map[string]any{"text": "нет id"}, 400, "missing required parameter: id")
	client.expectError(t, "DELETE", "/messages?id=0", user.Token, nil, 400, "")
	client.expectError(t, "PATCH", "/messages?id=9223372036854775807", user.Token, map[string]any{"text": "нет сообщения"}, 404, "message not found")
	client.expectError(t, "DELETE", "/messages?id=9223372036854775807", user.Token, nil, 404, "message not found")
}

func TestMessageAuthentication(t *testing.T) {
	client := newTestClient(t)
	for _, token := range []string{"", "invalid-token"} {
		for _, method := range []string{"GET", "POST", "PATCH", "DELETE"} {
			client.expectError(t, method, "/messages?chat_id=1&id=1", token, nil, 401, "unauthorized")
		}
	}
}

func TestMessageChatIntegration(t *testing.T) {
	client := newTestClient(t)
	owner := client.authenticatedUser(t)
	reader := client.authenticatedUser(t)
	chat := createChat(t, client, owner.Token, map[string]any{
		"type":       "group",
		"title":      "проверка переписки",
		"member_ids": []int64{reader.ID},
	})
	message := client.sendMessage(t, owner, chat.ID, "последнее сообщение")
	chats := readJSON[[]models.ChatListItem](t, client.request(t, "GET", "/chats", reader.Token, nil, 200))
	if len(chats) != 1 || chats[0].LastMessage == nil || chats[0].LastMessage.ID != message.ID {
		t.Fatal("sending a message must update the chat preview")
	}
	removeMember(t, client, reader.Token, chat.ID, reader.ID)
	client.expectError(t, "GET", fmt.Sprintf("/messages?chat_id=%d", chat.ID), reader.Token, nil, 403, "forbidden")
	client.request(t, "DELETE", fmt.Sprintf("/chats?id=%d", chat.ID), owner.Token, nil, 200)
	countSQL(t, client.db, "SELECT count(*) FROM messages WHERE chat_id=$1", 0, chat.ID)
}
