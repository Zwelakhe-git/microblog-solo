package models

import "github.com/google/uuid"

type Subscription struct {
	FollowerId  uuid.UUID `json:"follower_id"`
	FollowingId uuid.UUID `json:"following_id"`
}
