package schemas

import (
	"time"

	"github.com/google/uuid"
)

type Author struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	AvatarURL *string   `json:"avatar_url"`
	Bio       *string   `json:"bio"`
	Location  *string   `json:"location"`
	CreatedAt time.Time `json:"created_at"`
}

type Media struct {
	ID   uuid.UUID `json:"id"`
	URL  string    `json:"url"`
	Type string    `json:"type"`
}

type PostRead struct {
	ID        uuid.UUID  `json:"id"`
	Author    Author     `json:"author"`
	Text      *string    `json:"text"`
	Media     []Media    `json:"media"`
	IsHidden  bool       `json:"is_hidden"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}

type PostPage struct {
	Items      []PostRead `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}
