package integration_test

import (
	"strings"
	"testing"
)

func TestUserRenameAndValidation(t *testing.T) {
	client := newTestClient(t)
	user := client.createUser(t, "", 0)
	user.Token = client.login(t, user, testPassword)

	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		client.expectError(t, method, userURL(user.ID), "", nil, 401, "unauthorized")
		for _, id := range []string{"0", "-1", "abc", "9223372036854775808"} {
			client.expectError(t, method, "/users?id="+id, user.Token, nil, 400, "")
		}
	}
	for _, body := range []any{nil, "not an object", []string{"invalid"}} {
		client.expectError(t, "POST", "/users", "", body, 400, "invalid JSON body")
		client.expectError(t, "PATCH", userURL(user.ID), user.Token, body, 400, "invalid JSON body")
	}
	for _, body := range []map[string]any{
		{"username": "ab"},
		{"password": strings.Repeat("я", 37)},
		{"email": "invalid-email"},
	} {
		client.expectError(t, "PATCH", userURL(user.ID), user.Token, body, 400, "")
	}

	newName := client.nextUsername()
	data := client.request(t, "PATCH", userURL(user.ID), user.Token, map[string]any{
		"username":   newName,
		"privileges": map[string]any{"ignored": true},
	}, 200)
	updated := readJSON[testUser](t, data)
	if updated.Username != newName || updated.Privileges != 0 {
		t.Fatal("username must change without elevating privileges")
	}
	client.expectError(t, "POST", "/auth/login", "", map[string]any{
		"username": user.Username,
		"password": testPassword,
	}, 401, "invalid credentials")
	user.Username = newName
	_ = client.login(t, user, testPassword)
	client.request(t, "GET", userURL(user.ID), user.Token, nil, 200)
}

func TestUserUpdateConflictIsAtomic(t *testing.T) {
	client := newTestClient(t)
	user := client.createUser(t, "", 0)
	other := client.createUser(t, "", 0)
	user.Token = client.login(t, user, testPassword)
	client.expectError(t, "PATCH", userURL(user.ID), user.Token, map[string]any{
		"email":    other.Email,
		"password": "New-password-123!",
	}, 409, "email already taken")

	client.request(t, "GET", "/users", user.Token, nil, 200)
	_ = client.login(t, user, testPassword)
	countSQL(t, client.db, "SELECT count(*) FROM users WHERE id=$1 AND password_version=1", 1, user.ID)
}
