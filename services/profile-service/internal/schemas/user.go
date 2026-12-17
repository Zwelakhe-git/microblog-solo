package schemas

import (
	"github.com/google/uuid"
	"profile_service/internal/models"
	"time"
)

type UserRead struct {
	ID        uuid.UUID   `json:"id"`
	Username  string      `json:"username"`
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

type UpdateProfileRequest struct {
	Username *string `json:"username"`
	Bio      *string `json:"bio"`
	Location *string `json:"location"`
}

type UserSummary struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	AvatarUrl *string   `json:"avatar_url"`
}
