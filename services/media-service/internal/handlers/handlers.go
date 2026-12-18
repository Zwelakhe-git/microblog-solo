// Package handlers — HTTP-обработчики media-service.
// Зависимости (БД и MinIO) передаются через интерфейсы, поэтому в тестах
// их заменяют фейками без настоящей БД и MinIO.
package handlers

import (
	"context"
	"io"
	"time"

	"media_service/internal/media"

	"github.com/google/uuid"
)

// FileStore — таблицы media.files и media.post_media (реализация: store.Store).
type FileStore interface {
	Create(ctx context.Context, f media.File) (media.File, error)
	Get(ctx context.Context, id uuid.UUID) (media.File, error)
	List(ctx context.Context, ids []uuid.UUID) ([]media.File, error)
	Delete(ctx context.Context, id uuid.UUID) error
	SetAvatar(ctx context.Context, id, userID uuid.UUID, processed media.StoredObject) (*media.File, error)
	AttachToPost(ctx context.Context, ids []uuid.UUID, ownerID, postID uuid.UUID, urlBase string) ([]media.File, error)
}

// ObjectStorage — содержимое файлов (реализация: storage.Minio).
type ObjectStorage interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadSeekCloser, error) // Seek нужен для Range-запросов
	Delete(ctx context.Context, key string) error
}

type Handlers struct {
	Files     FileStore
	Objects   ObjectStorage
	PublicURL string // префикс ссылок на файлы, например /api/v1/media
}

// MediaResponse — файл в ответах API (схема Media в openapi).
type MediaResponse struct {
	ID          uuid.UUID `json:"id"`
	URL         string    `json:"url"`
	Type        string    `json:"type"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}

func (h *Handlers) toResponse(f media.File) MediaResponse {
	return MediaResponse{
		ID:          f.ID,
		URL:         media.URL(h.PublicURL, f.ID),
		Type:        f.FileType,
		ContentType: f.ContentType,
		SizeBytes:   f.SizeBytes,
		CreatedAt:   f.CreatedAt,
	}
}

// deleteObject удаляет объект из MinIO, не мешая ответу клиенту.
// Ошибку только логируем: строки в БД уже нет, лишний объект ни на что не влияет.
func (h *Handlers) deleteObject(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return h.Objects.Delete(ctx, key)
}
