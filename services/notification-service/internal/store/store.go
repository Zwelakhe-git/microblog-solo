// Package store — таблица notification.notifications.
package store

import (
	"context"
	"errors"

	"notification_service/internal/notification"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

const columns = `id, user_id, type::text, text, is_read, created_at`

type rowScanner interface{ Scan(dest ...any) error }

func scan(row rowScanner) (notification.Notification, error) {
	var n notification.Notification
	err := row.Scan(&n.ID, &n.UserID, &n.Type, &n.Text, &n.IsRead, &n.CreatedAt)
	return n, err
}

// CreateIfAbsent вставляет уведомление; если уведомление с таким dedup_key уже есть
// (повторная доставка события), ничего не делает и возвращает false.
func (s *Store) CreateIfAbsent(ctx context.Context, n notification.Notification) (bool, error) {
	var key *string
	if n.DedupKey != "" {
		key = &n.DedupKey
	}
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO notification.notifications (user_id, type, text, dedup_key)
		 VALUES ($1, $2::text::notification_type, $3, $4)
		 ON CONFLICT (dedup_key) WHERE dedup_key IS NOT NULL DO NOTHING`,
		n.UserID, n.Type, n.Text, key)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" { // нет такого пользователя
			return false, notification.ErrRecipientNotFound
		}
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// List — уведомления пользователя, новые первыми. after — курсор предыдущей страницы.
func (s *Store) List(ctx context.Context, userID uuid.UUID, unreadOnly bool, limit int, after *notification.Cursor) ([]notification.Notification, error) {
	var afterTime, afterID any // NULL, если курсора нет
	if after != nil {
		afterTime, afterID = after.CreatedAt, after.ID
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+columns+` FROM notification.notifications
		 WHERE user_id = $1
		   AND (NOT $2::bool OR NOT is_read)
		   AND ($3::timestamptz IS NULL OR (created_at, id) < ($3::timestamptz, $4::uuid))
		 ORDER BY created_at DESC, id DESC
		 LIMIT $5`,
		userID, unreadOnly, afterTime, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []notification.Notification{}
	for rows.Next() {
		n, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

func (s *Store) CountUnread(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM notification.notifications WHERE user_id = $1 AND NOT is_read`, userID).Scan(&n)
	return n, err
}

func (s *Store) Get(ctx context.Context, id uuid.UUID) (notification.Notification, error) {
	n, err := scan(s.pool.QueryRow(ctx,
		`SELECT `+columns+` FROM notification.notifications WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return notification.Notification{}, notification.ErrNotFound
	}
	return n, err
}

func (s *Store) SetRead(ctx context.Context, id uuid.UUID, read bool) (notification.Notification, error) {
	n, err := scan(s.pool.QueryRow(ctx,
		`UPDATE notification.notifications SET is_read = $2 WHERE id = $1 RETURNING `+columns, id, read))
	if errors.Is(err, pgx.ErrNoRows) {
		return notification.Notification{}, notification.ErrNotFound
	}
	return n, err
}
