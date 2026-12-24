package exceptions

import "errors"

// Тексты — из docs/BASELINE.md, раздел «эндпоинты: чаты».
var (
	ErrForbidden          = errors.New("forbidden")
	ErrChatNotFound       = errors.New("chat not found")
	ErrInvalidChatType    = errors.New("type must be private or group")
	ErrMissingMemberIDs   = errors.New("missing required field: member_ids")
	ErrPrivateChatMembers = errors.New("private chat must have exactly one other member")
	ErrOwnerCannotLeave   = errors.New("owner cannot leave the chat; delete the chat instead")
)
