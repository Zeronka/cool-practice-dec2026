package integration_test

import (
	"fmt"
	"testing"

	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/seed"
)

func TestDemoSeed(t *testing.T) {
	client := newInProcessClient(t)
	for range 2 {
		if err := seed.Run(t.Context(), client.db); err != nil {
			t.Fatal(err)
		}
	}
	countSQL(t, client.db, "SELECT count(*) FROM users", 6)
	countSQL(t, client.db, "SELECT count(*) FROM chats", 2)
	countSQL(t, client.db, "SELECT count(*) FROM chat_members", 8)
	countSQL(t, client.db, "SELECT count(*) FROM messages", 5)
	countSQL(t, client.db, "SELECT count(*) FROM users WHERE password_version=1", 6)

	var groupID, privateID int64
	if err := client.db.QueryRow(t.Context(), "SELECT id FROM chats WHERE type='group'").Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if err := client.db.QueryRow(t.Context(), "SELECT id FROM chats WHERE type='private'").Scan(&privateID); err != nil {
		t.Fatal(err)
	}
	for _, account := range seed.Accounts() {
		var user testUser
		err := client.db.QueryRow(t.Context(), `SELECT id, username, email, privileges FROM users WHERE username=$1`, account.Username).
			Scan(&user.ID, &user.Username, &user.Email, &user.Privileges)
		if err != nil {
			t.Fatal(err)
		}
		token := client.login(t, user, account.Password)
		chats := readJSON[[]models.ChatListItem](t, client.request(t, "GET", "/chats", token, nil, 200))
		expectedChats := 1
		if account.Username == "demo_ivan" || account.Username == "demo_masha" {
			expectedChats = 2
		}
		if len(chats) != expectedChats {
			t.Fatal("demo user must see the prepared conversations")
		}
		for _, chat := range chats {
			if chat.LastMessage == nil {
				t.Fatal("demo conversations must have a message preview")
			}
		}
		history := readJSON[[]models.Message](t, client.request(t, "GET", fmt.Sprintf("/messages?chat_id=%d", groupID), token, nil, 200))
		if len(history) != 3 {
			t.Fatal("every demo user must see the prepared group conversation")
		}
		if account.Username == "demo_ivan" || account.Username == "demo_masha" {
			history := readJSON[[]models.Message](t, client.request(t, "GET", fmt.Sprintf("/messages?chat_id=%d", privateID), token, nil, 200))
			if len(history) != 2 {
				t.Fatal("private demo conversation must contain two messages")
			}
		}
	}
}

func TestDemoSeedCollisionRollsBack(t *testing.T) {
	db := newTestDatabase(t)
	execSQL(t, db, `INSERT INTO users (username, password, email)
		VALUES ('demo_masha', 'preserved-hash', 'existing@example.com')`)
	if err := seed.Run(t.Context(), db); err == nil {
		t.Fatal("seed must not overwrite an existing account")
	}
	countSQL(t, db, "SELECT count(*) FROM users", 1)
	countSQL(t, db, "SELECT count(*) FROM chats", 0)
	countSQL(t, db, "SELECT count(*) FROM messages", 0)
	countSQL(t, db, "SELECT count(*) FROM users WHERE username='demo_masha' AND password='preserved-hash'", 1)
}
