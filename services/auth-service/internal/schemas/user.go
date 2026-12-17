package schemas

import (
	"auth_service/internal/models"
	"time"
	"github.com/google/uuid"
)

type UserRead struct {
	ID        uuid.UUID   `json:"id"`
	Username  string      `json:"username"`
	Login string
	Role      models.Role `json:"role"`
	Status    string      `json:"status"`
	AvatarUrl *string     `json:"avatar_url"`
	Bio       *string     `json:"bio"`
	Location  *string     `json:"location"`
	CreatedAt *time.Time  `json:"created_at"`
}

type UserCreate struct {
	Username  string
	Login     string
	AvatarUrl *string
	Bio       *string
	Location  *string
}