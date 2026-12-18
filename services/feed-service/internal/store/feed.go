package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Querier is satisfied by *pgxpool.Pool, pgx.Tx and *pgx.Conn.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type PostRow struct {
	ID              uuid.UUID
	Text            *string
	CreatedAt       time.Time
	UpdatedAt       *time.Time
	AuthorID        uuid.UUID
	AuthorName      string
	AuthorRole      string
	AuthorStatus    string
	AuthorAvatar    *string
	AuthorBio       *string
	AuthorLocation  *string
	AuthorCreatedAt time.Time
}

type Feed struct {
	db Querier
}

func NewFeed(db Querier) *Feed {
	return &Feed{db: db}
}

const followingQuery = `
	SELECT p.id, p.text, p.created_at, p.updated_at,
	       u.id, pr.username, u.role, u.status, pr.avatar_url, pr.bio, pr.location, pr.created_at
	FROM profile.subscriptions s
	JOIN post.posts p ON p.author_id = s.following_id
	JOIN auth.users u ON u.id = p.author_id
	JOIN profile.profiles pr ON pr.id = u.id
	WHERE s.follower_id = $1 AND p.status = 'active' AND u.status = 'active'
	  AND ($2::timestamptz IS NULL OR (p.created_at, p.id) < ($2, $3::uuid))
	ORDER BY p.created_at DESC, p.id DESC
	LIMIT $4`

// Following returns visible posts of the accounts the viewer follows, newest
// first, starting after the cursor (keyset pagination on created_at, id).
func (f *Feed) Following(ctx context.Context, viewer uuid.UUID, limit int, after *Cursor) ([]PostRow, error) {
	var createdAt *time.Time
	var id uuid.UUID
	if after != nil {
		createdAt, id = &after.CreatedAt, after.ID
	}

	rows, err := f.db.Query(ctx, followingQuery, viewer, createdAt, id, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (PostRow, error) {
		var p PostRow
		err := row.Scan(&p.ID, &p.Text, &p.CreatedAt, &p.UpdatedAt,
			&p.AuthorID, &p.AuthorName, &p.AuthorRole, &p.AuthorStatus,
			&p.AuthorAvatar, &p.AuthorBio, &p.AuthorLocation, &p.AuthorCreatedAt)
		return p, err
	})
}
