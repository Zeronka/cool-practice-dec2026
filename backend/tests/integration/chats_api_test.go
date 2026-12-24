package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// JSON-сценарии раздела «эндпоинты: чаты» из docs/BASELINE.md. Набор, как и
// users API, вызывает настоящий backend: нужны USER_API_BASE_URL и
// USER_API_DATABASE_URL (см. «Полный chats API» в README).

// chatRecord — форма ответа чата без состава (post и patch /chats).
type chatRecord struct {
	ID        int64     `json:"id"`
	Title     *string   `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	Type      string    `json:"type"`
	OwnerID   int64     `json:"owner_id"`
}

func TestChatList(t *testing.T) {
	client := newTestClient(t)

	me, other, outsider := chatUser(t, client), chatUser(t, client), chatUser(t, client)
	for _, token := range []string{"", "invalid-token"} {
		client.expectError(t, "GET", "/chats", token, nil, 401, "unauthorized")
	}
	if got := string(client.request(t, "GET", "/chats", me.Token, nil, 200)); got != "[]" {
		t.Fatalf("chats of a new user = %s, want []", got)
	}

	// Три чата без сообщений: в списке они идут по дате создания.
	first := createChat(t, client, me.Token, map[string]any{"type": "private", "member_ids": []int64{other.ID}})
	second := createChat(t, client, me.Token, map[string]any{"title": "рабочий чат", "type": "group", "member_ids": []int64{other.ID}})
	third := createChat(t, client, me.Token, map[string]any{"type": "private", "member_ids": []int64{outsider.ID}})
	setChatCreatedAt(t, client, first.ID, "2026-01-01")
	setChatCreatedAt(t, client, second.ID, "2026-01-02")
	setChatCreatedAt(t, client, third.ID, "2026-01-03")
	if got := chatListIDs(chatList(t, client, me.Token)); !slices.Equal(got, []int64{third.ID, second.ID, first.ID}) {
		t.Fatalf("chats without messages = %v, want newest created first", got)
	}

	// Сообщение поднимает чат наверх по id последнего сообщения; чат без
	// сообщений остаётся в конце.
	insertMessage(t, client, second.ID, me.ID, "всем привет")
	insertMessage(t, client, first.ID, other.ID, "привет")
	list := chatList(t, client, me.Token)
	if got := chatListIDs(list); !slices.Equal(got, []int64{first.ID, second.ID, third.ID}) {
		t.Fatalf("chats = %v, want the chat with the freshest message first", got)
	}

	// Элемент списка: чат, members в короткой форме и last_message.
	chatAssertKeys(t, list[0], "id", "title", "created_at", "type", "owner_id", "members", "last_message")
	last := list[0]["last_message"].(map[string]any)
	chatAssertKeys(t, last, "id", "chat_id", "user_id", "sent_at", "edited_at", "text")
	if last["chat_id"] != float64(first.ID) || last["user_id"] != float64(other.ID) || last["text"] != "привет" || last["edited_at"] != nil {
		t.Fatalf("last_message = %v", last)
	}
	members := list[0]["members"].([]any)
	if len(members) != 2 {
		t.Fatalf("members = %v, want the current user and the interlocutor", members)
	}
	chatAssertKeys(t, members[0].(map[string]any), "id", "username", "privileges")
	if list[2]["last_message"] != nil {
		t.Fatalf("a chat without messages must have last_message = null, got %v", list[2]["last_message"])
	}

	// Только свои чаты — у всех, админы чужие переписки не читают.
	admin := client.createAdmin(t)
	if got := string(client.request(t, "GET", "/chats", admin.Token, nil, 200)); got != "[]" {
		t.Fatalf("administrator without chats = %s, want []", got)
	}
	if got := chatListIDs(chatList(t, client, outsider.Token)); !slices.Equal(got, []int64{third.ID}) {
		t.Fatalf("outsider chats = %v, want only the dialog with the current user", got)
	}

	// get /chats?id=x — чат с составом участников.
	detail := readJSON[map[string]any](t, client.request(t, "GET", chatURL(second.ID), me.Token, nil, 200))
	chatAssertKeys(t, detail, "id", "title", "created_at", "type", "owner_id", "members")
	if detail["title"] != "рабочий чат" || detail["type"] != "group" || detail["owner_id"] != float64(me.ID) {
		t.Fatalf("chat = %v", detail)
	}
	if got := chatMemberNames(t, detail); !slices.Equal(got, []string{me.Username, other.Username}) {
		t.Fatalf("members = %v, want %s and %s", got, me.Username, other.Username)
	}
	client.expectError(t, "GET", "/chats?id=", me.Token, nil, 400, "missing required parameter: id")
	client.expectError(t, "GET", "/chats?id=abc", me.Token, nil, 400, "invalid parameter: id")
	client.expectError(t, "GET", chatURL(9223372036854775807), me.Token, nil, 404, "chat not found")
	client.expectError(t, "GET", chatURL(first.ID), outsider.Token, nil, 403, "forbidden")
	client.expectError(t, "GET", chatURL(first.ID), admin.Token, nil, 403, "forbidden")
}

func TestChatCreate(t *testing.T) {
	client := newTestClient(t)

	me, other, third := chatUser(t, client), chatUser(t, client), chatUser(t, client)

	// Личный диалог создаётся один раз; повторный запрос возвращает его же.
	created := readJSON[map[string]any](t, client.request(t, "POST", "/chats", me.Token, map[string]any{
		"type": "private", "member_ids": []int64{other.ID},
	}, 201))
	chatAssertKeys(t, created, "id", "title", "created_at", "type", "owner_id")
	if created["title"] != nil || created["type"] != "private" || created["owner_id"] != float64(me.ID) {
		t.Fatalf("private chat = %v", created)
	}
	dialog := chatID(created)
	for _, request := range []struct {
		token string
		body  map[string]any
	}{
		{me.Token, map[string]any{"type": "private", "member_ids": []int64{other.ID}}},
		// Свой id и дубликаты в member_ids игнорируются.
		{me.Token, map[string]any{"type": "private", "member_ids": []int64{me.ID, other.ID, other.ID}}},
		// Тот же диалог с другой стороны.
		{other.Token, map[string]any{"type": "private", "member_ids": []int64{me.ID}}},
	} {
		existing := readJSON[map[string]any](t, client.request(t, "POST", "/chats", request.token, request.body, 200))
		if chatID(existing) != dialog {
			t.Fatalf("existing dialog must be returned, got %v", existing)
		}
	}
	countSQL(t, client.db, `SELECT count(*) FROM chats WHERE id = $1`, 1, dialog)
	if got := memberIDs(t, client, dialog); !slices.Equal(got, []int64{me.ID, other.ID}) {
		t.Fatalf("private chat members = %v, want exactly two users", got)
	}

	// Групповой чат: создатель добавляется сам, дубликаты и его id игнорируются.
	group := readJSON[map[string]any](t, client.request(t, "POST", "/chats", me.Token, map[string]any{
		"title": "рабочий чат", "type": "group", "member_ids": []int64{me.ID, other.ID, other.ID, third.ID},
	}, 201))
	chatAssertKeys(t, group, "id", "title", "created_at", "type", "owner_id")
	if group["title"] != "рабочий чат" || group["type"] != "group" || group["owner_id"] != float64(me.ID) {
		t.Fatalf("group chat = %v", group)
	}
	if got := memberIDs(t, client, chatID(group)); !slices.Equal(got, []int64{me.ID, other.ID, third.ID}) {
		t.Fatalf("group members = %v, want the owner and two invited users", got)
	}

	// Ошибки создания не оставляют после себя чатов.
	for _, tc := range []struct {
		body    any
		status  int
		message string
	}{
		{map[string]any{"type": "group", "title": "без участников"}, 400, "missing required field: member_ids"},
		{map[string]any{"type": "group", "title": "только я", "member_ids": []int64{me.ID}}, 400, "missing required field: member_ids"},
		{map[string]any{"title": "без типа", "member_ids": []int64{other.ID}}, 400, "missing required field: type"},
		{map[string]any{"type": "channel", "member_ids": []int64{other.ID}}, 400, "type must be private or group"},
		{map[string]any{"type": "group", "member_ids": []int64{other.ID}}, 400, "missing required field: title"},
		{map[string]any{"type": "group", "title": "", "member_ids": []int64{other.ID}}, 400, "title must be 1-64 characters"},
		{map[string]any{"type": "group", "title": strings.Repeat("я", 65), "member_ids": []int64{other.ID}}, 400, "title must be 1-64 characters"},
		{map[string]any{"type": "private", "member_ids": []int64{other.ID, third.ID}}, 400, "private chat must have exactly one other member"},
		{map[string]any{"type": "private", "member_ids": []int64{me.ID}}, 400, "private chat must have exactly one other member"},
		{map[string]any{"type": "private", "member_ids": []int64{9223372036854775807}}, 404, "user not found"},
		{map[string]any{"type": "group", "title": "нет юзера", "member_ids": []int64{other.ID, 9223372036854775807}}, 404, "user not found"},
		{map[string]any{"type": "group", "title": "тест", "member_ids": []string{"not-a-number"}}, 400, "invalid request body"},
		{"not an object", 400, "invalid request body"},
	} {
		client.expectError(t, "POST", "/chats", me.Token, tc.body, tc.status, tc.message)
	}
	countSQL(t, client.db, `SELECT count(*) FROM chat_members WHERE user_id = $1`, 2, me.ID)
}

func TestChatUpdateAndDelete(t *testing.T) {
	client := newTestClient(t)

	owner, member := chatUser(t, client), chatUser(t, client)
	admin := client.createAdmin(t)
	group := createChat(t, client, owner.Token, map[string]any{"title": "рабочий чат", "type": "group", "member_ids": []int64{member.ID}})

	// patch /chats?id=x — название меняют только владелец или админ.
	client.expectError(t, "PATCH", "/chats", owner.Token, map[string]any{"title": "новое"}, 400, "missing required parameter: id")
	client.expectError(t, "PATCH", chatURL(group.ID), owner.Token, map[string]any{}, 400, "missing required field: title")
	client.expectError(t, "PATCH", chatURL(group.ID), owner.Token, map[string]any{"title": strings.Repeat("я", 65)}, 400, "title must be 1-64 characters")
	client.expectError(t, "PATCH", chatURL(group.ID), member.Token, map[string]any{"title": "новое название"}, 403, "forbidden")
	client.expectError(t, "PATCH", chatURL(9223372036854775807), owner.Token, map[string]any{"title": "новое название"}, 404, "chat not found")
	updated := readJSON[map[string]any](t, client.request(t, "PATCH", chatURL(group.ID), owner.Token, map[string]any{"title": "новое название"}, 200))
	chatAssertKeys(t, updated, "id", "title", "created_at", "type", "owner_id")
	if updated["id"] != float64(group.ID) || updated["title"] != "новое название" || updated["type"] != "group" {
		t.Fatalf("updated chat = %v", updated)
	}
	// Админ меняет название только в чатах, где сам участник.
	client.expectError(t, "PATCH", chatURL(group.ID), admin.Token, map[string]any{"title": "от админа"}, 403, "forbidden")
	execSQL(t, client.db, `INSERT INTO chat_members (chat_id, user_id) VALUES ($1, $2)`, group.ID, admin.ID)
	client.request(t, "PATCH", chatURL(group.ID), admin.Token, map[string]any{"title": "от админа"}, 200)

	// delete /chats?id=x — владелец удаляет свой чат, админ — любой.
	insertMessage(t, client, group.ID, member.ID, "привет")
	client.expectError(t, "DELETE", "/chats", owner.Token, nil, 400, "missing required parameter: id")
	client.expectError(t, "DELETE", chatURL(group.ID), member.Token, nil, 403, "forbidden")
	client.expectError(t, "DELETE", chatURL(9223372036854775807), owner.Token, nil, 404, "chat not found")
	client.expectError(t, "DELETE", chatURL(9223372036854775807), admin.Token, nil, 404, "chat not found")
	// Чужой чат (админ в нём не состоит) админ может удалить.
	foreign := createChat(t, client, member.Token, map[string]any{"title": "без админа", "type": "group", "member_ids": []int64{owner.ID}})
	countSQL(t, client.db, `SELECT count(*) FROM chat_members WHERE chat_id = $1 AND user_id = $2`, 0, foreign.ID, admin.ID)
	insertMessage(t, client, foreign.ID, owner.ID, "привет")
	for _, tc := range []struct {
		token string
		chat  chatRecord
	}{{admin.Token, foreign}, {owner.Token, group}} {
		deleted := readJSON[map[string]any](t, client.request(t, "DELETE", chatURL(tc.chat.ID), tc.token, nil, 200))
		if deleted["status"] != "deleted" || len(deleted) != 1 {
			t.Fatalf("delete response = %v, want status deleted", deleted)
		}
		// Каскад: участники и сообщения удаляются вместе с чатом.
		countSQL(t, client.db, `SELECT count(*) FROM chats WHERE id = $1`, 0, tc.chat.ID)
		countSQL(t, client.db, `SELECT count(*) FROM chat_members WHERE chat_id = $1`, 0, tc.chat.ID)
		countSQL(t, client.db, `SELECT count(*) FROM messages WHERE chat_id = $1`, 0, tc.chat.ID)
		client.expectError(t, "GET", chatURL(tc.chat.ID), tc.token, nil, 404, "chat not found")
	}
}

func TestChatMembers(t *testing.T) {
	client := newTestClient(t)

	owner, member, guest, outsider := chatUser(t, client), chatUser(t, client), chatUser(t, client), chatUser(t, client)
	admin := client.createAdmin(t)
	group := createChat(t, client, owner.Token, map[string]any{"title": "рабочий чат", "type": "group", "member_ids": []int64{member.ID}})
	dialog := createChat(t, client, owner.Token, map[string]any{"type": "private", "member_ids": []int64{guest.ID}})

	// post /chats/members — добавляет любой участник; повторное добавление
	// ничего не меняет.
	add := map[string]any{"chat_id": group.ID, "user_id": guest.ID}
	for range 2 {
		added := readJSON[map[string]any](t, client.request(t, "POST", "/chats/members", member.Token, add, 200))
		if added["chat_id"] != float64(group.ID) || added["user_id"] != float64(guest.ID) || len(added) != 2 {
			t.Fatalf("add member response = %v", added)
		}
	}
	if got := memberIDs(t, client, group.ID); !slices.Equal(got, []int64{owner.ID, member.ID, guest.ID}) {
		t.Fatalf("members after add = %v", got)
	}
	// В private состав не меняют, а не участнику хелпер отвечает раньше.
	client.expectError(t, "POST", "/chats/members", owner.Token, map[string]any{"chat_id": dialog.ID, "user_id": member.ID}, 400, "private chat must have exactly one other member")
	client.expectError(t, "POST", "/chats/members", member.Token, map[string]any{"chat_id": dialog.ID, "user_id": member.ID}, 403, "forbidden")
	client.expectError(t, "POST", "/chats/members", outsider.Token, add, 403, "forbidden")
	client.expectError(t, "POST", "/chats/members", admin.Token, add, 403, "forbidden")
	client.expectError(t, "POST", "/chats/members", member.Token, map[string]any{"chat_id": group.ID, "user_id": 9223372036854775807}, 404, "user not found")
	client.expectError(t, "POST", "/chats/members", member.Token, map[string]any{"chat_id": 9223372036854775807, "user_id": guest.ID}, 404, "chat not found")
	client.expectError(t, "POST", "/chats/members", member.Token, map[string]any{"user_id": guest.ID}, 400, "missing required field: chat_id")
	client.expectError(t, "POST", "/chats/members", member.Token, map[string]any{"chat_id": group.ID}, 400, "missing required field: user_id")

	// delete /chats/members — выйти может любой участник.
	removeMember(t, client, member.Token, group.ID, member.ID)
	if got := memberIDs(t, client, group.ID); !slices.Equal(got, []int64{owner.ID, guest.ID}) {
		t.Fatalf("members after leave = %v", got)
	}
	// Убрать чужого может владелец.
	removeMember(t, client, owner.Token, group.ID, guest.ID)
	if got := memberIDs(t, client, group.ID); !slices.Equal(got, []int64{owner.ID}) {
		t.Fatalf("members after removal = %v", got)
	}
	client.request(t, "POST", "/chats/members", owner.Token, map[string]any{"chat_id": group.ID, "user_id": member.ID}, 200)

	// Убрать чужого без прав владельца или админа нельзя.
	client.expectError(t, "DELETE", memberURL(group.ID, owner.ID), member.Token, nil, 403, "forbidden")
	client.expectError(t, "DELETE", memberURL(group.ID, member.ID), outsider.Token, nil, 403, "forbidden")
	client.expectError(t, "DELETE", memberURL(group.ID, member.ID), admin.Token, nil, 403, "forbidden")
	// Владелец не выходит из своей группы.
	client.expectError(t, "DELETE", memberURL(group.ID, owner.ID), owner.Token, nil, 400, "owner cannot leave the chat; delete the chat instead")
	countSQL(t, client.db, `SELECT count(*) FROM chat_members WHERE chat_id = $1`, 2, group.ID)

	// Админ — участник чата — убирает чужих наравне с владельцем, но не
	// владельца: тот не покидает свою группу и руками админа.
	client.request(t, "POST", "/chats/members", owner.Token, map[string]any{"chat_id": group.ID, "user_id": admin.ID}, 200)
	detail := readJSON[map[string]any](t, client.request(t, "GET", chatURL(group.ID), admin.Token, nil, 200))
	if got := chatMemberNames(t, detail); !slices.Equal(got, []string{owner.Username, member.Username, admin.Username}) {
		t.Fatalf("members = %v", got)
	}
	client.expectError(t, "DELETE", memberURL(group.ID, owner.ID), admin.Token, nil, 400, "owner cannot leave the chat; delete the chat instead")
	removeMember(t, client, admin.Token, group.ID, member.ID)

	client.expectError(t, "DELETE", memberURL(9223372036854775807, owner.ID), owner.Token, nil, 404, "chat not found")
	client.expectError(t, "DELETE", memberURL(group.ID, 9223372036854775807), owner.Token, nil, 404, "user not found")
	// Пользователь есть, но не в чате.
	client.expectError(t, "DELETE", memberURL(group.ID, outsider.ID), owner.Token, nil, 404, "user not found")
	client.expectError(t, "DELETE", "/chats/members?user_id="+strconv.FormatInt(owner.ID, 10), owner.Token, nil, 400, "missing required parameter: chat_id")
	client.expectError(t, "DELETE", "/chats/members?chat_id="+strconv.FormatInt(group.ID, 10), owner.Token, nil, 400, "missing required parameter: user_id")

	// Выход из личного диалога удаляет его целиком — «общее правило чистки».
	insertMessage(t, client, dialog.ID, owner.ID, "привет")
	removeMember(t, client, guest.Token, dialog.ID, guest.ID)
	countSQL(t, client.db, `SELECT count(*) FROM chats WHERE id = $1`, 0, dialog.ID)
	countSQL(t, client.db, `SELECT count(*) FROM chat_members WHERE chat_id = $1`, 0, dialog.ID)
	countSQL(t, client.db, `SELECT count(*) FROM messages WHERE chat_id = $1`, 0, dialog.ID)
	// Запрет на выход — только про группы: владелец личнего диалога выходит
	// на общих основаниях.
	owned := createChat(t, client, member.Token, map[string]any{"type": "private", "member_ids": []int64{outsider.ID}})
	removeMember(t, client, member.Token, owned.ID, member.ID)
	countSQL(t, client.db, `SELECT count(*) FROM chats WHERE id = $1`, 0, owned.ID)
}

// TestChatCreatePrivateConcurrently — одновременные запросы на личный диалог
// одной пары дают один чат: один ответ 201, остальные 200.
func TestChatCreatePrivateConcurrently(t *testing.T) {
	client := newTestClient(t)

	me, other := chatUser(t, client), chatUser(t, client)
	body, err := json.Marshal(map[string]any{"type": "private", "member_ids": []int64{other.ID}})
	if err != nil {
		t.Fatal(err)
	}

	const attempts = 16
	statuses := make(chan int, attempts)
	start := make(chan struct{})
	for range attempts {
		go func() {
			<-start
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, client.baseURL+"/chats", bytes.NewReader(body))
			if err != nil {
				statuses <- 0
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+me.Token)
			res, err := client.httpClient.Do(req)
			if err != nil {
				statuses <- 0
				return
			}
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			statuses <- res.StatusCode
		}()
	}
	close(start)

	created := 0
	for range attempts {
		switch status := <-statuses; status {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Fatalf("POST /chats: status = %d, want 200 or 201", status)
		}
	}
	if created != 1 {
		t.Fatalf("private chat created %d times, want exactly once", created)
	}
	countSQL(t, client.db, `
		SELECT count(*) FROM chats c
		WHERE c.type = 'private'
		  AND EXISTS (SELECT 1 FROM chat_members m WHERE m.chat_id = c.id AND m.user_id = $1)
		  AND EXISTS (SELECT 1 FROM chat_members m WHERE m.chat_id = c.id AND m.user_id = $2)
	`, 1, me.ID, other.ID)
}

// chatUser создаёт пользователя и сразу авторизует его.
func chatUser(t *testing.T, client *testClient) testUser {
	t.Helper()
	user := client.createUser(t, "", 0)
	user.Token = client.login(t, user, testPassword)
	return user
}

// createChat создаёт чат от имени пользователя и ждёт статус 201.
func createChat(t *testing.T, client *testClient, token string, body map[string]any) chatRecord {
	t.Helper()
	return readJSON[chatRecord](t, client.request(t, "POST", "/chats", token, body, 201))
}

// removeMember выходит из чата или убирает участника и ждёт статус 200.
func removeMember(t *testing.T, client *testClient, token string, chatID, userID int64) {
	t.Helper()
	removed := readJSON[map[string]any](t, client.request(t, "DELETE", memberURL(chatID, userID), token, nil, 200))
	if removed["status"] != "removed" || len(removed) != 1 {
		t.Fatalf("remove member response = %v, want status removed", removed)
	}
}

// insertMessage пишет сообщение напрямую в БД: эндпоинты сообщений — задача #23.
func insertMessage(t *testing.T, client *testClient, chatID, userID int64, text string) {
	t.Helper()
	execSQL(t, client.db, `INSERT INTO messages (chat_id, user_id, text) VALUES ($1, $2, $3)`, chatID, userID, text)
}

// setChatCreatedAt задаёт дату создания чата: от неё зависит порядок чатов без сообщений.
func setChatCreatedAt(t *testing.T, client *testClient, chatID int64, createdAt string) {
	t.Helper()
	execSQL(t, client.db, `UPDATE chats SET created_at = $2 WHERE id = $1`, chatID, createdAt)
}

// memberIDs читает из БД состав чата.
func memberIDs(t *testing.T, client *testClient, chatID int64) []int64 {
	t.Helper()
	rows, err := client.db.Query(t.Context(), `SELECT user_id FROM chat_members WHERE chat_id = $1 ORDER BY user_id`, chatID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

// chatList читает список чатов пользователя.
func chatList(t *testing.T, client *testClient, token string) []map[string]any {
	t.Helper()
	return readJSON[[]map[string]any](t, client.request(t, "GET", "/chats", token, nil, 200))
}

// chatListIDs — id чатов в том порядке, каком их вернул список.
func chatListIDs(list []map[string]any) []int64 {
	ids := make([]int64, len(list))
	for i, item := range list {
		ids[i] = chatID(item)
	}
	return ids
}

// chatMemberNames — имена участников из поля members в порядке ответа.
func chatMemberNames(t *testing.T, chat map[string]any) []string {
	t.Helper()
	members := chat["members"].([]any)
	names := make([]string, len(members))
	for i, member := range members {
		names[i] = member.(map[string]any)["username"].(string)
	}
	return names
}

// chatID читает id чата из ответа.
func chatID(chat map[string]any) int64 {
	return int64(chat["id"].(float64))
}

// chatAssertKeys проверяет, что объект ответа содержит ровно эти ключи.
func chatAssertKeys(t *testing.T, object map[string]any, want ...string) {
	t.Helper()
	got := make([]string, 0, len(object))
	for key := range object {
		got = append(got, key)
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("object keys = %v, want %v", got, want)
	}
}

func chatURL(id int64) string {
	return "/chats?id=" + strconv.FormatInt(id, 10)
}

// memberURL — путь к delete /chats/members?chat_id&user_id.
func memberURL(chatID, userID int64) string {
	return "/chats/members?chat_id=" + strconv.FormatInt(chatID, 10) + "&user_id=" + strconv.FormatInt(userID, 10)
}
