package schemas

// CreateChat — тело post /chats. MemberIDs — участники без создателя:
// его бэк добавляет сам.
type CreateChat struct {
	Type      string  `json:"type"`
	Title     *string `json:"title"`
	MemberIDs []int64 `json:"member_ids"`
}

// UpdateChat — тело patch /chats?id=x.
type UpdateChat struct {
	Title *string `json:"title"`
}

// AddChatMember — тело post /chats/members.
type AddChatMember struct {
	ChatID int64 `json:"chat_id"`
	UserID int64 `json:"user_id"`
}
