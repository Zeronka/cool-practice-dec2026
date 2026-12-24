package schemas

type CreateMessage struct {
	ChatID *int64  `json:"chat_id"`
	Text   *string `json:"text"`
}

type UpdateMessage struct {
	Text *string `json:"text"`
}
