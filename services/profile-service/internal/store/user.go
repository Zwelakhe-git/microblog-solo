package store

import (
	"context"
	"errors"
	"fmt"
	"profile_service/internal/database"
	"profile_service/internal/models"
	"profile_service/internal/schemas"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
)

var ErrNotFound = errors.New("not found")

func userExists(ctx context.Context, userId uuid.UUID) (bool, error) {
	var exists bool
	if err := database.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM auth.users WHERE id = $1 AND status = 'active')", userId).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func GetAllUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	rows, err := database.Pool.Query(ctx, "SELECT u.id, p.username, u.login, u.role, u.status, p.avatar_url, p.bio, p.location FROM profile.profiles p JOIN auth.users u USING (id)")

	if err != nil {
		return nil, fmt.Errorf("query users %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Username, &u.Login, &u.Role, &u.Status, &u.AvatarUrl, &u.Bio, &u.Location); err != nil {
			return nil, fmt.Errorf("Scan of user: %w", err)
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func GetUser(ctx context.Context, userID uuid.UUID) (schemas.UserRead, error) {
	var u schemas.UserRead = schemas.UserRead{}
	err := database.Pool.QueryRow(ctx, "SELECT u.id, p.username, u.role, u.status, p.avatar_url, p.bio, p.location, p.created_at FROM profile.profiles p JOIN auth.users u USING (id) WHERE u.status = 'active' AND p.id = $1", userID).Scan(&u.ID, &u.Username, &u.Role, &u.Status, &u.AvatarUrl, &u.Bio, &u.Location, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	if err != nil {
		return u, fmt.Errorf("get user %s: %w", userID, err)
	}

	return u, nil
}

func UpdateAvatar(ctx context.Context, userId uuid.UUID, url string) (bool, error) {
	sql := "UPDATE profile.profiles p SET avatar_url = $1 FROM auth.users u WHERE u.id = p.id AND u.status = 'active' AND p.id = $2"
	tag, err := database.Pool.Exec(ctx, sql, url, userId)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func UpdateUsername(ctx context.Context, userId uuid.UUID, username string) (bool, error) {
	sql := "UPDATE profile.profiles p SET username = $1 FROM auth.users u WHERE u.id = p.id AND u.status = 'active' AND p.id = $2"
	tag, err := database.Pool.Exec(ctx, sql, username, userId)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func UpdateLocation(ctx context.Context, userId uuid.UUID, location string) (bool, error) {
	sql := "UPDATE profile.profiles p SET location = $1 FROM auth.users u WHERE u.id = p.id AND u.status = 'active' AND p.id = $2"
	tag, err := database.Pool.Exec(ctx, sql, location, userId)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func UpdateBio(ctx context.Context, userId uuid.UUID, bio string) (bool, error) {
	sql := "UPDATE profile.profiles p SET bio = $1 FROM auth.users u WHERE u.id = p.id AND u.status = 'active' AND p.id = $2"
	tag, err := database.Pool.Exec(ctx, sql, bio, userId)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func GetAvatarUrl(ctx context.Context, userId uuid.UUID) (*string, error) {
	sql := "SELECT p.avatar_url FROM profile.profiles p JOIN auth.users u USING (id) WHERE u.status = 'active' AND p.id = $1"
	var url *string
	err := database.Pool.QueryRow(ctx, sql, userId).Scan(&url)
	if err != nil {
		return nil, err
	}
	return url, nil
}

func DeleteAccount(ctx context.Context, userId uuid.UUID) error {
	sql := "SELECT auth.delete_active_account($1)"
	_, err := database.Pool.Exec(ctx, sql, userId)
	if err != nil {
		return err
	}
	//tag.RowsAffected()
	return nil
}

func ListFollow(ctx context.Context, userId uuid.UUID, limit int, following bool) ([]schemas.UserSummary, error) {
	var users []schemas.UserSummary = []schemas.UserSummary{}
	const followerSQL string = "SELECT u.id, p.username, p.avatar_url FROM profile.subscriptions s JOIN auth.users u ON u.id = s.follower_id JOIN profile.profiles p ON p.id = u.id WHERE u.status = 'active' AND s.following_id = $1 ORDER BY s.created_at DESC, s.follower_id DESC LIMIT $2"
	const followingSQL string = "SELECT u.id, p.username, p.avatar_url FROM profile.subscriptions s JOIN auth.users u ON u.id = s.following_id JOIN profile.profiles p ON p.id = u.id WHERE u.status = 'active' AND s.follower_id = $1 ORDER BY s.created_at DESC, s.following_id DESC LIMIT $2"
	var sql string
	exists, err := userExists(ctx, userId)
	if err != nil {
		return users, err
	}
	if !exists {
		return users, ErrNotFound
	}
	if following {
		sql = followingSQL
	} else {
		sql = followerSQL
	}
	rows, err := database.Pool.Query(ctx, sql, userId, limit)
	if err != nil {
		return users, err
	}
	defer rows.Close()

	for rows.Next() {
		var u schemas.UserSummary

		if err := rows.Scan(&u.ID, &u.Username, &u.AvatarUrl); err != nil {
			return users, err
		}
		users = append(users, u)
	}

	return users, rows.Err()
}
func Follow(ctx context.Context, followerId uuid.UUID, followingId uuid.UUID) error {
	followingExists, err := userExists(ctx, followingId)
	if err != nil {
		return err
	}
	if !followingExists {
		return ErrNotFound
	}
	sql := "INSERT INTO profile.subscriptions (follower_id,following_id) VALUES ($1,$2) ON CONFLICT DO NOTHING"
	_, err = database.Pool.Exec(ctx, sql, followerId, followingId)

	if err != nil {
		return err
	}
	return nil
}

func Unfollow(ctx context.Context, followerId uuid.UUID, followingId uuid.UUID) error {
	followingExists, err := userExists(ctx, followingId)
	if err != nil {
		return err
	}
	if !followingExists {
		return ErrNotFound
	}
	sql := "DELETE FROM profile.subscriptions WHERE follower_id = $1 AND following_id = $2"
	_, err = database.Pool.Exec(ctx, sql, followerId, followingId)
	if err != nil {
		return err
	}
	return nil
}
