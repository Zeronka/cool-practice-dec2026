package models

import "time"

type User struct {
	ID              int64
	Username        string
	PasswordHash    string `json:"-"`
	Email           string
	RegisteredAt    time.Time
	Privileges      int
	PasswordVersion int64
}

// AuthUser содержит поля пользователя, необходимые для проверки сессии.
type AuthUser struct {
	ID              int64
	Username        string
	Privileges      int
	PasswordVersion int64
}
