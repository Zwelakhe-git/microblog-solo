package handlers

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"media_service/internal/apperr"
	"media_service/internal/httpx"
	"media_service/internal/media"
	"media_service/internal/reqctx"

	"github.com/google/uuid"
)

func parseMediaID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("mediaId"))
	if err != nil {
		return uuid.Nil, apperr.BadRequest("invalid media id")
	}
	return id, nil
}

// Upload — POST /api/v1/media (multipart/form-data, поле "file").
// Файл сохраняется «неприкреплённым»: его видит только владелец, пока он не станет
// аватаром или не будет прикреплён к посту.
func (h *Handlers) Upload(w http.ResponseWriter, r *http.Request) error {
	userID := reqctx.UserID(r.Context())

	r.Body = http.MaxBytesReader(w, r.Body, media.MaxRequestSize)
	file, header, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return apperr.TooLarge("file is too large")
		}
		return apperr.BadRequest(`multipart field "file" is required`)
	}
	defer file.Close()
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll() // временные файлы на диске
	}

	// Формат определяем по первым байтам, а не по имени файла или заголовку клиента.
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return apperr.BadRequest("cannot read file")
	}
	if n == 0 {
		return apperr.BadRequest("file is empty")
	}
	contentType := http.DetectContentType(head[:n])
	kind, ok := media.Detect(contentType)
	if !ok {
		return apperr.UnsupportedType("allowed formats: jpeg, png, webp, mp4, webm")
	}
	if header.Size > kind.MaxSize {
		return apperr.TooLarge("file is too large: max " + strconv.FormatInt(kind.MaxSize>>20, 10) + " MB for " + kind.FileType)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return apperr.Internal(err)
	}

	id := uuid.New()
	f := media.File{
		ID:          id,
		OwnerID:     *userID,
		ObjectKey:   media.ObjectKey(*userID, id, kind.Ext),
		ContentType: contentType,
		FileType:    kind.FileType,
		SizeBytes:   header.Size,
	}
	if err := h.Objects.Put(r.Context(), f.ObjectKey, file, f.SizeBytes, f.ContentType); err != nil {
		return apperr.Dependency("storage unavailable", err)
	}
	created, err := h.Files.Create(r.Context(), f)
	if err != nil {
		// строка не записалась — убираем объект, чтобы он не висел в MinIO
		if delErr := h.deleteObject(r.Context(), f.ObjectKey); delErr != nil {
			slog.Warn("orphan object left in storage", "key", f.ObjectKey, "error", delErr)
		}
		return apperr.Internal(err)
	}
	return httpx.WriteJSON(w, http.StatusCreated, h.toResponse(created))
}

// GetURL — GET /api/v1/media/{mediaId}/url.
// Неприкреплённый файл виден только владельцу; для остальных его «нет» (404).
func (h *Handlers) GetURL(w http.ResponseWriter, r *http.Request) error {
	id, err := parseMediaID(r)
	if err != nil {
		return err
	}
	f, err := h.Files.Get(r.Context(), id)
	if errors.Is(err, media.ErrNotFound) {
		return apperr.NotFound("media not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if !f.Attached() && f.OwnerID != *reqctx.UserID(r.Context()) {
		return apperr.NotFound("media not found")
	}
	return httpx.WriteJSON(w, http.StatusOK, h.toResponse(f))
}

// GetFile — GET /api/v1/media/{mediaId}/file, без токена.
// Это постоянная ссылка из avatar_url и post_media.file_url: браузер открывает её
// в <img>/<video> и не может передать Authorization. Поэтому отдаём только
// прикреплённые файлы — они и так публичны (аватар, пост).
func (h *Handlers) GetFile(w http.ResponseWriter, r *http.Request) error {
	id, err := parseMediaID(r)
	if err != nil {
		return err
	}
	f, err := h.Files.Get(r.Context(), id)
	if errors.Is(err, media.ErrNotFound) || (err == nil && !f.Attached()) {
		return apperr.NotFound("media not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}

	obj, err := h.Objects.Get(r.Context(), f.ObjectKey)
	if errors.Is(err, media.ErrObjectNotFound) {
		return apperr.NotFound("media not found")
	}
	if err != nil {
		return apperr.Dependency("storage unavailable", err)
	}
	defer obj.Close()

	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=86400") // файл по id не меняется
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// ServeContent сам ставит Content-Length и обрабатывает Range (206 Partial Content),
	// If-Modified-Since и HEAD — без этого видео нельзя перематывать.
	http.ServeContent(w, r, "", f.CreatedAt, obj)
	return nil
}

// Delete — DELETE /api/v1/media/{mediaId}. Удалить можно только свой
// неприкреплённый файл: файлы постов удаляются вместе с постом, аватар — заменой.
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) error {
	id, err := parseMediaID(r)
	if err != nil {
		return err
	}
	f, err := h.Files.Get(r.Context(), id)
	if errors.Is(err, media.ErrNotFound) {
		return apperr.NotFound("media not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if f.OwnerID != *reqctx.UserID(r.Context()) {
		return apperr.Forbidden("media belongs to another user")
	}
	if f.Attached() {
		return apperr.Conflict("media is attached and cannot be deleted")
	}

	if err := h.Files.Delete(r.Context(), id); err != nil {
		if errors.Is(err, media.ErrAttached) {
			return apperr.Conflict("media is attached and cannot be deleted")
		}
		return apperr.Internal(err)
	}
	if err := h.deleteObject(r.Context(), f.ObjectKey); err != nil {
		slog.Warn("orphan object left in storage", "key", f.ObjectKey, "error", err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
