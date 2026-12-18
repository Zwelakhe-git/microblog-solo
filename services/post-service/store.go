package main

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type author struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	AvatarURL *string   `json:"avatar_url"`
	Bio       *string   `json:"bio"`
	Location  *string   `json:"location"`
	CreatedAt time.Time `json:"created_at"`
}

type media struct {
	ID   uuid.UUID `json:"id"`
	URL  string    `json:"url"`
	Type string    `json:"type"`
}

type post struct {
	ID        uuid.UUID  `json:"id"`
	Author    author     `json:"author"`
	Text      *string    `json:"text"`
	Media     []media    `json:"media"`
	IsHidden  bool       `json:"is_hidden"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}

type postStore struct{ pool *pgxpool.Pool }

const postColumns = `
	SELECT p.id, p.text, p.created_at, p.updated_at,
	       u.id, pr.username, u.role, u.status, pr.avatar_url, pr.bio, pr.location, pr.created_at
	`

const joinAuthor = `
	JOIN auth.users u ON u.id = p.author_id
	JOIN profile.profiles pr ON pr.id = u.id
`

func scanPost(row pgx.Row) (post, error) {
	p := post{Media: []media{}}
	err := row.Scan(&p.ID, &p.Text, &p.CreatedAt, &p.UpdatedAt,
		&p.Author.ID, &p.Author.Username, &p.Author.Role, &p.Author.Status,
		&p.Author.AvatarURL, &p.Author.Bio, &p.Author.Location, &p.Author.CreatedAt)
	return p, err
}

func (s postStore) create(ctx context.Context, authorID uuid.UUID, text string) (post, error) {
	const query = `
		WITH inserted AS (
			INSERT INTO post.posts (author_id, text)
			SELECT u.id, $2 FROM auth.users u
			JOIN profile.profiles pr ON pr.id = u.id
			WHERE u.id = $1 AND u.status = 'active'
			RETURNING id, author_id, text, created_at, updated_at
		)
	` + postColumns + `FROM inserted p ` + joinAuthor
	return scanPost(s.pool.QueryRow(ctx, query, authorID, text))
}

func (s postStore) get(ctx context.Context, id uuid.UUID) (post, error) {
	const query = postColumns + `FROM post.posts p ` + joinAuthor + `WHERE p.id = $1 AND p.status = 'active' AND u.status = 'active'`
	return scanPost(s.pool.QueryRow(ctx, query, id))
}
