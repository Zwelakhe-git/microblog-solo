package schemas

import (
	"time"

	"github.com/google/uuid"
)

type Media struct {
	ID   uuid.UUID `json:"id"`
	Url  string    `json:"url"`
	Type MediaType `json:"type"`
}

type Post struct {
	ID        uuid.UUID  `json:"id"`
	Author    UserRead   `json:"author"`
	Text      *string    `json:"text"`
	Media     []Media    `json:"media"`
	IsHidden  bool       `json:"is_hidden"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}
