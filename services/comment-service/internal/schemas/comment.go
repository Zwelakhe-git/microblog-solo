package schemas

import (
	"time"

	"github.com/google/uuid"
)

type CreateCommentRequest struct {
	Text          *string    `json:"text"`
	ParentID      *uuid.UUID `json:"parent_id"`
	ReplyToUserID *uuid.UUID `json:"reply_to_user_id"`
}

type UpdateCommentRequest struct {
	Text *string `json:"text"`
}

type Author struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	AvatarURL *string   `json:"avatar_url"`
}

type CommentRead struct {
	ID            uuid.UUID  `json:"id"`
	PostID        uuid.UUID  `json:"post_id"`
	Author        Author     `json:"author"`
	ParentID      *uuid.UUID `json:"parent_id"`
	ReplyToUserID *uuid.UUID `json:"reply_to_user_id"`
	Text          string     `json:"text"`
	IsDeleted     bool       `json:"is_deleted"`
	LikesCount    int        `json:"likes_count"`
	IsLiked       bool       `json:"is_liked"`
	RepliesCount  int        `json:"replies_count"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     *time.Time `json:"updated_at"`
}

type CommentPage struct {
	Items      []CommentRead `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}
