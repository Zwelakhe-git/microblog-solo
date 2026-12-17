package store

import (
	"auth_service/internal/database"
	"auth_service/internal/models"
	"auth_service/internal/schemas"
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
)

var ErrNotFound = errors.New("not found")
var ErrUserConflict = errors.New("user already exists")

func GetAllUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	rows, err := database.Pool.Query(ctx, "SELECT u.id, p.username, u.login, u.role, u.status, p.avatar_url, p.bio, p.location FROM auth.users u JOIN profile.profiles p USING (id)")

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

func CreateUser(ctx context.Context,
	username string,
	login string,
	passwordHash string,
	avatarUrl *string,
	bio *string,
	location *string,
) (schemas.UserRead, error) {
	user := schemas.UserRead{
		ID:        uuid.New(),
		Username:  username,
		Login:     login,
		AvatarUrl: avatarUrl,
		Bio:       bio,
		Location:  location,
	}

	const query = "SELECT role, status, created_at FROM auth.register_user($1, $2, $3, $4, $5, $6, $7)"
	err := database.Pool.QueryRow(ctx, query, user.ID, login, passwordHash, username, avatarUrl, bio, location).
		Scan(&user.Role, &user.Status, &user.CreatedAt)
	if err != nil {
		return schemas.UserRead{}, err
	}

	return user, nil
}

func GetUser(ctx context.Context, userID uuid.UUID) (schemas.UserRead, error) {
	var u schemas.UserRead = schemas.UserRead{}
	err := database.Pool.QueryRow(ctx, "SELECT u.id, p.username, u.login, u.role, u.status, u.created_at FROM auth.users u JOIN profile.profiles p USING (id) WHERE u.id = $1", userID).Scan(&u.ID, &u.Username, &u.Login, &u.Role, &u.Status, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	if err != nil {
		return u, fmt.Errorf("get user %s: %w", userID, err)
	}

	return u, nil
}
