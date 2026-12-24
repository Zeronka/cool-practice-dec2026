package schemas

import (
	"encoding/json"
	"time"
)

type CreateUser struct {
	Username   *string         `json:"username"`
	Password   *string         `json:"password"`
	Email      *string         `json:"email"`
	Privileges json.RawMessage `json:"privileges"`
}

type LoginUser struct {
	Username *string `json:"username"`
	Password *string `json:"password"`
}

type UpdateUser struct {
	Username   *string         `json:"username"`
	Password   *string         `json:"password"`
	Email      *string         `json:"email"`
	Privileges json.RawMessage `json:"privileges"`
}

type UserResponse struct {
	ID              int64      `json:"id"`
	Username        string     `json:"username"`
	Email           *string    `json:"email,omitempty"`
	Privileges      int        `json:"privileges"`
	RegisteredAt    *time.Time `json:"registered_at,omitempty"`
	PasswordVersion *int64     `json:"password_version,omitempty"`
	Token           string     `json:"token,omitempty"`
}

type LoginResponse struct {
	Token     string       `json:"token"`
	ExpiresIn int          `json:"expires_in"`
	User      UserResponse `json:"user"`
}
