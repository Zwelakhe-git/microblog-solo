package handlers

import (
	"context"
	"net/http"

	"feed_service/internal/apperr"
	"feed_service/internal/httpx"
	"feed_service/internal/reqctx"
	"feed_service/internal/schemas"
	"feed_service/internal/store"

	"github.com/google/uuid"
)

type FeedStore interface {
	Following(ctx context.Context, viewer uuid.UUID, limit int, after *store.Cursor) ([]store.PostRow, error)
}

type Feed struct {
	Store FeedStore
}

func toPostRead(p store.PostRow) schemas.PostRead {
	return schemas.PostRead{
		ID: p.ID,
		Author: schemas.Author{
			ID:        p.AuthorID,
			Username:  p.AuthorName,
			Role:      p.AuthorRole,
			Status:    p.AuthorStatus,
			AvatarURL: p.AuthorAvatar,
			Bio:       p.AuthorBio,
			Location:  p.AuthorLocation,
			CreatedAt: p.AuthorCreatedAt,
		},
		Text:      p.Text,
		Media:     []schemas.Media{},
		CreatedAt: p.CreatedAt,
		UpdatedAt: p.UpdatedAt,
	}
}

// Following serves GET /api/v1/feed/following.
func (h *Feed) Following(w http.ResponseWriter, r *http.Request) error {
	me := reqctx.UserId(r.Context())
	if me == nil {
		return apperr.NotAuthorized("authentication required")
	}

	limit, err := httpx.ParseLimit(r)
	if err != nil {
		return apperr.BadRequest("Limit must be between 1 and 100")
	}

	var after *store.Cursor
	if q := r.URL.Query(); q.Has("cursor") {
		c, err := store.DecodeCursor(q.Get("cursor"))
		if err != nil {
			return apperr.BadRequest("Invalid cursor")
		}
		after = &c
	}

	rows, err := h.Store.Following(r.Context(), *me, limit+1, after)
	if err != nil {
		return apperr.Internal(err)
	}

	page := schemas.PostPage{Items: make([]schemas.PostRead, 0, min(len(rows), limit))}
	if len(rows) > limit {
		last := rows[limit-1]
		next := store.EncodeCursor(store.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		page.NextCursor = &next
		rows = rows[:limit]
	}
	for _, row := range rows {
		page.Items = append(page.Items, toPostRead(row))
	}
	return httpx.WriteJSON(w, http.StatusOK, page)
}
