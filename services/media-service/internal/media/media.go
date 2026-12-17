// Package media — модель файла и правила, общие для обработчиков и БД.
// Здесь нет ни HTTP, ни SQL, поэтому пакет легко тестировать.
package media

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Типы файлов — значения из CHECK таблиц media.files и media.post_media.
// GIF в таблицах допустим, но по требованиям не принимается (см. kinds).
const (
	TypeImage = "image"
	TypeVideo = "video"
)

// Назначение файла: nil — загружен, но ещё никуда не прикреплён.
const (
	PurposeAvatar = "avatar"
	PurposePost   = "post"
)

const (
	MaxImageSize   = 10 << 20  // 10 MB
	MaxAvatarSize  = 5 << 20   // 5 MB — требование к аватару
	MaxVideoSize   = 100 << 20 // 100 MB
	MaxRequestSize = MaxVideoSize + 1<<20
	MaxPostMedia   = 4
)

// Ошибки уровня данных. Обработчики переводят их в HTTP-коды.
var (
	ErrNotFound     = errors.New("media not found")
	ErrForbidden    = errors.New("media belongs to another user")
	ErrAttached     = errors.New("media is already attached")
	ErrTooMany      = errors.New("too many media files for one post")
	ErrPostNotFound = errors.New("post not found")

	// ErrObjectNotFound — строка в БД есть, а объекта в хранилище нет.
	ErrObjectNotFound = errors.New("object not found in storage")
)

type File struct {
	ID          uuid.UUID
	OwnerID     uuid.UUID
	ObjectKey   string // ключ объекта в MinIO
	ContentType string // например image/png
	FileType    string // image | video
	SizeBytes   int64
	Purpose     *string    // nil | avatar | post
	PostID      *uuid.UUID // заполнен, если Purpose == post
	CreatedAt   time.Time
}

// StoredObject — объект в хранилище: куда положили и что это.
type StoredObject struct {
	Key         string
	ContentType string
	Size        int64
}

// Attached — файл уже используется (аватар или пост) и поэтому виден всем.
func (f File) Attached() bool { return f.Purpose != nil }

// Kind — что мы знаем о разрешённом формате.
type Kind struct {
	FileType string
	Ext      string
	MaxSize  int64
}

var kinds = map[string]Kind{
	"image/jpeg": {TypeImage, ".jpg", MaxImageSize},
	"image/png":  {TypeImage, ".png", MaxImageSize},
	"image/webp": {TypeImage, ".webp", MaxImageSize},
	"video/mp4":  {TypeVideo, ".mp4", MaxVideoSize},
	"video/webm": {TypeVideo, ".webm", MaxVideoSize},
}

// Detect возвращает формат по Content-Type или false, если формат не разрешён.
func Detect(contentType string) (Kind, bool) {
	k, ok := kinds[contentType]
	return k, ok
}

// ObjectKey — путь объекта в бакете: media/<владелец>/<id><расширение>.
func ObjectKey(ownerID, id uuid.UUID, ext string) string {
	return "media/" + ownerID.String() + "/" + id.String() + ext
}

// URL — постоянная ссылка на файл. Её сохраняют profile (avatar_url) и post (post_media.file_url).
// base — публичный префикс, например /api/v1/media или https://host/api/v1/media.
func URL(base string, id uuid.UUID) string {
	return base + "/" + id.String() + "/file"
}

// AvatarKey — ключ обработанного аватара (квадрат, JPEG).
func AvatarKey(ownerID, id uuid.UUID) string {
	return ObjectKey(ownerID, id, "_avatar.jpg")
}
