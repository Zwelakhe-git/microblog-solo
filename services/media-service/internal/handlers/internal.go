package handlers

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"

	"media_service/internal/apperr"
	"media_service/internal/httpx"
	"media_service/internal/imaging"
	"media_service/internal/media"

	"github.com/google/uuid"
)

// Внутренние эндпоинты /internal/* вызывают другие сервисы внутри кластера.
// Gateway их наружу не пропускает, поэтому токен здесь не проверяется.

const maxInternalBody = 64 << 10

// SetAvatar — POST /internal/avatars {"media_id","user_id"} → {"url"}.
// Вызывает profile-service из PUT /api/v1/users/me/avatar.
// По требованиям аватар: JPEG/PNG/WebP до 5 МБ; сохраняется обрезанным по центру
// до квадрата и сжатым до 500 КБ. Оригинал после обработки удаляется.
func (h *Handlers) SetAvatar(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		MediaID uuid.UUID `json:"media_id"`
		UserID  uuid.UUID `json:"user_id"`
	}
	if err := httpx.DecodeJSON(w, r, maxInternalBody, &in); err != nil {
		return err
	}
	if in.MediaID == uuid.Nil || in.UserID == uuid.Nil {
		return apperr.BadRequest("media_id and user_id are required")
	}

	f, err := h.Files.Get(r.Context(), in.MediaID)
	if errors.Is(err, media.ErrNotFound) {
		return apperr.NotFound("media not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if f.OwnerID != in.UserID {
		return apperr.Forbidden("media belongs to another user")
	}
	if f.FileType != media.TypeImage {
		return apperr.BadRequest("media is not an image")
	}
	if f.SizeBytes > media.MaxAvatarSize {
		return apperr.BadRequest("avatar must be at most 5 MB")
	}
	if f.Purpose != nil && *f.Purpose != media.PurposeAvatar {
		return apperr.BadRequest("media is attached to a post")
	}

	url := map[string]string{"url": media.URL(h.PublicURL, f.ID)}
	if f.Purpose != nil {
		return httpx.WriteJSON(w, http.StatusOK, url) // уже аватар — повторный вызов
	}

	processed, err := h.processAvatar(r, f)
	if err != nil {
		return err
	}

	previous, err := h.Files.SetAvatar(r.Context(), in.MediaID, in.UserID, processed)
	if err != nil {
		h.cleanup(r, processed.Key) // строка не обновилась — обработанный файл не нужен
		if errors.Is(err, media.ErrAttached) {
			return apperr.BadRequest("media is attached to a post")
		}
		return apperr.Internal(err)
	}

	if f.ObjectKey != processed.Key {
		h.cleanup(r, f.ObjectKey) // оригинал заменён обработанной версией
	}
	if previous != nil {
		h.cleanup(r, previous.ObjectKey) // прежний аватар
	}
	return httpx.WriteJSON(w, http.StatusOK, url)
}

// processAvatar читает оригинал из хранилища, обрезает и сжимает его
// и кладёт результат рядом под ключом media.AvatarKey.
func (h *Handlers) processAvatar(r *http.Request, f media.File) (media.StoredObject, error) {
	src, err := h.Objects.Get(r.Context(), f.ObjectKey)
	if errors.Is(err, media.ErrObjectNotFound) {
		return media.StoredObject{}, apperr.NotFound("media not found")
	}
	if err != nil {
		return media.StoredObject{}, apperr.Dependency("storage unavailable", err)
	}
	defer src.Close()

	data, err := imaging.Avatar(src)
	switch {
	case errors.Is(err, imaging.ErrDecode):
		return media.StoredObject{}, apperr.BadRequest("cannot decode image")
	case errors.Is(err, imaging.ErrTooLarge):
		return media.StoredObject{}, apperr.BadRequest("image cannot be compressed to 500 KB")
	case err != nil:
		return media.StoredObject{}, apperr.Internal(err)
	}

	obj := media.StoredObject{
		Key:         media.AvatarKey(f.OwnerID, f.ID),
		ContentType: "image/jpeg",
		Size:        int64(len(data)),
	}
	if err := h.Objects.Put(r.Context(), obj.Key, bytes.NewReader(data), obj.Size, obj.ContentType); err != nil {
		return media.StoredObject{}, apperr.Dependency("storage unavailable", err)
	}
	return obj, nil
}

// cleanup удаляет ненужный объект; ошибку только логирует.
func (h *Handlers) cleanup(r *http.Request, key string) {
	if err := h.deleteObject(r.Context(), key); err != nil {
		slog.Warn("orphan object left in storage", "key", key, "error", err)
	}
}

// AttachToPost — POST /internal/attachments
// {"post_id","owner_id","media_ids":[...]} → {"items":[Media...]}.
// Для post-service: прикрепить загруженные файлы к созданному посту (AttachMedia в архитектуре).
func (h *Handlers) AttachToPost(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		PostID   uuid.UUID   `json:"post_id"`
		OwnerID  uuid.UUID   `json:"owner_id"`
		MediaIDs []uuid.UUID `json:"media_ids"`
	}
	if err := httpx.DecodeJSON(w, r, maxInternalBody, &in); err != nil {
		return err
	}
	if in.PostID == uuid.Nil || in.OwnerID == uuid.Nil {
		return apperr.BadRequest("post_id and owner_id are required")
	}
	if len(in.MediaIDs) == 0 || len(in.MediaIDs) > media.MaxPostMedia {
		return apperr.BadRequest("media_ids must contain 1 to 4 items")
	}
	seen := make(map[uuid.UUID]bool, len(in.MediaIDs))
	for _, id := range in.MediaIDs {
		if id == uuid.Nil || seen[id] {
			return apperr.BadRequest("media_ids must be unique non-empty UUIDs")
		}
		seen[id] = true
	}

	files, err := h.Files.AttachToPost(r.Context(), in.MediaIDs, in.OwnerID, in.PostID, h.PublicURL)
	switch {
	case errors.Is(err, media.ErrNotFound):
		return apperr.NotFound("media not found")
	case errors.Is(err, media.ErrPostNotFound):
		return apperr.NotFound("post not found")
	case errors.Is(err, media.ErrForbidden):
		return apperr.Forbidden("media belongs to another user")
	case errors.Is(err, media.ErrAttached):
		return apperr.Conflict("media is already attached")
	case errors.Is(err, media.ErrTooMany):
		return apperr.BadRequest("a post can have at most 4 media files")
	case err != nil:
		return apperr.Internal(err)
	}
	return h.writeItems(w, files)
}

// URLs — POST /internal/urls {"media_ids":[...]} → {"items":[Media...]}.
// Для ленты и постов: получить ссылки сразу на много файлов (GetUrls в архитектуре).
// Несуществующие и неприкреплённые файлы в ответ не попадают.
func (h *Handlers) URLs(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		MediaIDs []uuid.UUID `json:"media_ids"`
	}
	if err := httpx.DecodeJSON(w, r, maxInternalBody, &in); err != nil {
		return err
	}
	if len(in.MediaIDs) > 100 {
		return apperr.BadRequest("at most 100 media_ids per request")
	}
	if len(in.MediaIDs) == 0 {
		return h.writeItems(w, nil)
	}
	files, err := h.Files.List(r.Context(), in.MediaIDs)
	if err != nil {
		return apperr.Internal(err)
	}
	attached := files[:0]
	for _, f := range files {
		if f.Attached() {
			attached = append(attached, f)
		}
	}
	return h.writeItems(w, attached)
}

func (h *Handlers) writeItems(w http.ResponseWriter, files []media.File) error {
	items := make([]MediaResponse, 0, len(files))
	for _, f := range files {
		items = append(items, h.toResponse(f))
	}
	return httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
