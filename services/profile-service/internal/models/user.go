package models

import (
	"github.com/google/uuid"
	"time"
)

type User struct {
	ID           uuid.UUID  `json:"id"`
	Username     string     `json:"username"`
	Login        string     `json:"login"`
	PasswordHash string     `json:"-"`
	Role         Role       `json:"role"`
	Status       string     `json:"status"`
	AvatarUrl    *string    `json:"avatar_url"`
	Bio          *string    `json:"bio"`
	Location     *string    `json:"location"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    *time.Time `json:"updated_at"`
}
