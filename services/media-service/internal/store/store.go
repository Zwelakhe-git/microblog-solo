// Package store — работа с таблицами media.files и media.post_media.
package store

import (
	"context"
	"errors"
	"fmt"

	"media_service/internal/media"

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

const fileColumns = `id, owner_id, object_key, content_type, file_type, size_bytes, purpose, post_id, created_at`

// rowScanner — общее у pgx.Row и pgx.Rows, чтобы scanFile работал с обоими.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanFile(row rowScanner) (media.File, error) {
	var f media.File
	err := row.Scan(&f.ID, &f.OwnerID, &f.ObjectKey, &f.ContentType, &f.FileType,
		&f.SizeBytes, &f.Purpose, &f.PostID, &f.CreatedAt)
	return f, err
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// Create сохраняет только что загруженный файл и возвращает его с created_at.
func (s *Store) Create(ctx context.Context, f media.File) (media.File, error) {
	err := s.pool.QueryRow(ctx,
		`INSERT INTO media.files (id, owner_id, object_key, content_type, file_type, size_bytes)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING created_at`,
		f.ID, f.OwnerID, f.ObjectKey, f.ContentType, f.FileType, f.SizeBytes,
	).Scan(&f.CreatedAt)
	return f, err
}

func (s *Store) Get(ctx context.Context, id uuid.UUID) (media.File, error) {
	f, err := scanFile(s.pool.QueryRow(ctx,
		`SELECT `+fileColumns+` FROM media.files WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return media.File{}, media.ErrNotFound
	}
	return f, err
}

// List возвращает существующие файлы из списка (отсутствующие просто пропускаются).
func (s *Store) List(ctx context.Context, ids []uuid.UUID) ([]media.File, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+fileColumns+` FROM media.files WHERE id = ANY($1::uuid[])`, uuidStrings(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []media.File{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// Delete удаляет файл, который ещё никуда не прикреплён.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM media.files WHERE id = $1 AND purpose IS NULL`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return media.ErrAttached // строку успели прикрепить между проверкой и удалением
	}
	return nil
}

// SetAvatar делает файл аватаром пользователя и записывает в строку обработанную
// версию (processed). Прежний аватар удаляется из таблицы и возвращается, чтобы
// обработчик удалил его объект из MinIO. Проверки владельца и типа делает обработчик.
func (s *Store) SetAvatar(ctx context.Context, id, userID uuid.UUID, processed media.StoredObject) (*media.File, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) // после Commit ничего не делает

	var previous *media.File
	prev, err := scanFile(tx.QueryRow(ctx,
		`SELECT `+fileColumns+` FROM media.files
		 WHERE owner_id = $1 AND purpose = 'avatar' AND id <> $2
		 FOR UPDATE`, userID, id))
	switch {
	case err == nil:
		previous = &prev
		if _, err := tx.Exec(ctx, `DELETE FROM media.files WHERE id = $1`, prev.ID); err != nil {
			return nil, err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}

	tag, err := tx.Exec(ctx,
		`UPDATE media.files
		 SET purpose = 'avatar', object_key = $3, content_type = $4, size_bytes = $5
		 WHERE id = $1 AND owner_id = $2 AND (purpose IS NULL OR purpose = 'avatar')`,
		id, userID, processed.Key, processed.ContentType, processed.Size)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, media.ErrAttached
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return previous, nil
}

// AttachToPost прикрепляет файлы к посту: пишет их в media.post_media
// и помечает в media.files. Всё в одной транзакции: либо все файлы, либо ни один.
// Повторный вызов с теми же файлами и тем же постом ничего не меняет.
func (s *Store) AttachToPost(ctx context.Context, ids []uuid.UUID, ownerID, postID uuid.UUID, urlBase string) ([]media.File, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx,
		`SELECT `+fileColumns+` FROM media.files WHERE id = ANY($1::uuid[]) FOR UPDATE`, uuidStrings(ids))
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]media.File, len(ids))
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		byID[f.ID] = f
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var toAttach []media.File
	result := make([]media.File, 0, len(ids))
	for _, id := range ids {
		f, ok := byID[id]
		switch {
		case !ok:
			return nil, fmt.Errorf("%w: %s", media.ErrNotFound, id)
		case f.OwnerID != ownerID:
			return nil, fmt.Errorf("%w: %s", media.ErrForbidden, id)
		case f.Purpose == nil:
			toAttach = append(toAttach, f)
		case *f.Purpose == media.PurposePost && f.PostID != nil && *f.PostID == postID:
			// уже прикреплён к этому посту — повторный вызов
		default:
			return nil, fmt.Errorf("%w: %s", media.ErrAttached, id)
		}
		result = append(result, f)
	}

	var existing int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM media.post_media WHERE post_id = $1`, postID).Scan(&existing); err != nil {
		return nil, err
	}
	if existing+len(toAttach) > media.MaxPostMedia {
		return nil, media.ErrTooMany
	}

	purpose := media.PurposePost
	for _, f := range toAttach {
		// id в post_media совпадает с id файла — так их легко сопоставить.
		_, err := tx.Exec(ctx,
			`INSERT INTO media.post_media (id, post_id, file_url, file_type) VALUES ($1, $2, $3, $4)`,
			f.ID, postID, media.URL(urlBase, f.ID), f.FileType)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation: поста нет
				return nil, media.ErrPostNotFound
			}
			return nil, err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE media.files SET purpose = 'post', post_id = $2 WHERE id = $1`, f.ID, postID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	for i := range result {
		result[i].Purpose = &purpose
		pid := postID
		result[i].PostID = &pid
	}
	return result, nil
}
