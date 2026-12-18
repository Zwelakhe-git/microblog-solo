// Package notification — модель уведомления и тексты. Без HTTP и SQL.
package notification

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Типы — значения ENUM notification_type в БД.
const (
	TypeReportResult = "report_result"
	TypeBanNotice    = "ban_notice"
	TypeNewReply     = "new_reply" // создаёт триггер БД при ответе на комментарий
)

const MaxTextLen = 500 // VARCHAR(500)

var (
	ErrNotFound  = errors.New("notification not found")
	ErrForbidden = errors.New("notification belongs to another user")
	// ErrRecipientNotFound — получателя нет в БД (аккаунт удалён).
	ErrRecipientNotFound = errors.New("recipient not found")
)

type Notification struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Type      string
	Text      string
	IsRead    bool
	CreatedAt time.Time
	// DedupKey — ключ события, из которого создано уведомление. Повторная доставка
	// того же события (RabbitMQ гарантирует «хотя бы один раз») не создаст дубль.
	DedupKey string
}

// Cursor — позиция в списке: последний показанный элемент (created_at, id).
type Cursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// Encode превращает курсор в непрозрачную строку для next_cursor.
func (c Cursor) Encode() string {
	raw := c.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

var ErrBadCursor = errors.New("invalid cursor")

func DecodeCursor(s string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, ErrBadCursor
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, ErrBadCursor
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return Cursor{}, ErrBadCursor
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return Cursor{}, ErrBadCursor
	}
	return Cursor{CreatedAt: t, ID: u}, nil
}

// Truncate обрезает текст до лимита колонки по символам, а не байтам (кириллица — 2 байта).
func Truncate(s string) string {
	r := []rune(s)
	if len(r) <= MaxTextLen {
		return s
	}
	return string(r[:MaxTextLen-1]) + "…"
}
