package models

import "time"

// Chat — чат в том виде, в каком его возвращают post и patch /chats.
type Chat struct {
	ID        int64     `json:"id"`
	Title     *string   `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	Type      string    `json:"type"`
	OwnerID   int64     `json:"owner_id"`
}

// ChatMember — короткая форма пользователя в составе чата: без email.
type ChatMember struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	Privileges int    `json:"privileges"`
}

// ChatWithMembers — чат с составом участников (get /chats?id=x).
type ChatWithMembers struct {
	Chat
	Members []ChatMember `json:"members"`
}

// ChatListItem — элемент get /chats: чат, состав и последнее сообщение
// (null, если сообщений нет).
type ChatListItem struct {
	ChatWithMembers
	LastMessage *Message `json:"last_message"`
}
