// Package handlers — HTTP API уведомлений. БД передаётся через интерфейс Store,
// поэтому в тестах её заменяет фейк.
package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"notification_service/internal/apperr"
	"notification_service/internal/httpx"
	"notification_service/internal/notification"
	"notification_service/internal/reqctx"

	"github.com/google/uuid"
)

type Store interface {
	List(ctx context.Context, userID uuid.UUID, unreadOnly bool, limit int, after *notification.Cursor) ([]notification.Notification, error)
	CountUnread(ctx context.Context, userID uuid.UUID) (int, error)
	Get(ctx context.Context, id uuid.UUID) (notification.Notification, error)
	SetRead(ctx context.Context, id uuid.UUID, read bool) (notification.Notification, error)
}

type Handlers struct {
	Store Store
}

// Item — уведомление в ответах API (схема Notification в openapi).
type Item struct {
	ID        uuid.UUID `json:"id"`
	Type      string    `json:"type"`
	Text      string    `json:"text"`
	IsRead    bool      `json:"is_read"`
	CreatedAt time.Time `json:"created_at"`
}

func toItem(n notification.Notification) Item {
	return Item{ID: n.ID, Type: n.Type, Text: n.Text, IsRead: n.IsRead, CreatedAt: n.CreatedAt}
}

type Page struct {
	Items       []Item  `json:"items"`
	NextCursor  *string `json:"next_cursor"`
	UnreadCount int     `json:"unread_count"` // для значка с числом на колокольчике
}

func parseLimit(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 20, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 100 {
		return 0, apperr.BadRequest("limit must be an integer between 1 and 100")
	}
	return n, nil
}

// List — GET /api/v1/notifications?limit=&cursor=&unread=true
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) error {
	userID := *reqctx.UserID(r.Context())
	q := r.URL.Query()

	limit, err := parseLimit(r)
	if err != nil {
		return err
	}
	var unreadOnly bool
	switch q.Get("unread") {
	case "", "false":
	case "true":
		unreadOnly = true
	default:
		return apperr.BadRequest("unread must be true or false")
	}
	var after *notification.Cursor
	if raw := q.Get("cursor"); raw != "" {
		c, err := notification.DecodeCursor(raw)
		if err != nil {
			return apperr.BadRequest("invalid cursor")
		}
		after = &c
	}

	// берём на один больше: если он пришёл — есть следующая страница
	list, err := h.Store.List(r.Context(), userID, unreadOnly, limit+1, after)
	if err != nil {
		return apperr.Internal(err)
	}
	page := Page{Items: make([]Item, 0, limit)}
	if len(list) > limit {
		list = list[:limit]
		last := list[len(list)-1]
		next := notification.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}.Encode()
		page.NextCursor = &next
	}
	for _, n := range list {
		page.Items = append(page.Items, toItem(n))
	}
	if page.UnreadCount, err = h.Store.CountUnread(r.Context(), userID); err != nil {
		return apperr.Internal(err)
	}
	return httpx.WriteJSON(w, http.StatusOK, page)
}

// MarkRead — PATCH /api/v1/notifications/{notificationId} {"is_read": true}
func (h *Handlers) MarkRead(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("notificationId"))
	if err != nil {
		return apperr.BadRequest("invalid notification id")
	}
	var in struct {
		IsRead *bool `json:"is_read"`
	}
	if err := httpx.DecodeJSON(w, r, 1<<10, &in); err != nil {
		return err
	}
	if in.IsRead == nil {
		return apperr.BadRequest("is_read is required")
	}

	n, err := h.Store.Get(r.Context(), id)
	if errors.Is(err, notification.ErrNotFound) {
		return apperr.NotFound("notification not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if n.UserID != *reqctx.UserID(r.Context()) {
		return apperr.Forbidden("notification belongs to another user")
	}
	if n.IsRead != *in.IsRead {
		if n, err = h.Store.SetRead(r.Context(), id, *in.IsRead); err != nil {
			return apperr.Internal(err)
		}
	}
	return httpx.WriteJSON(w, http.StatusOK, toItem(n))
}
