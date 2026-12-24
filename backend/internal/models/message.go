package models

import "time"

type Message struct {
	ID       int64      `json:"id"`
	ChatID   int64      `json:"chat_id"`
	UserID   int64      `json:"user_id"`
	SentAt   time.Time  `json:"sent_at"`
	EditedAt *time.Time `json:"edited_at"`
	Text     string     `json:"text"`
}
