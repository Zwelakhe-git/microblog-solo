package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"feed_service/internal/apperr"
	"feed_service/internal/reqctx"
	"feed_service/internal/schemas"
	"feed_service/internal/store"

	"github.com/google/uuid"
)

type fakeStore struct {
	rows   []store.PostRow
	err    error
	called bool
	limit  int
	after  *store.Cursor
}

func (f *fakeStore) Following(_ context.Context, _ uuid.UUID, limit int, after *store.Cursor) ([]store.PostRow, error) {
	f.called, f.limit, f.after = true, limit, after
	if f.err != nil {
		return nil, f.err
	}
	if len(f.rows) > limit {
		return f.rows[:limit], nil
	}
	return f.rows, nil
}

func newRequest(query string, me *uuid.UUID) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/feed/following"+query, nil)
	ctx, h := reqctx.New(r.Context())
	h.UserID = me
	return r.WithContext(ctx)
}

func wantStatus(t *testing.T, err error, status int) {
	t.Helper()
	var apiErr *apperr.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *apperr.APIError with status %d, got %v", status, err)
	}
	if apiErr.Status != status {
		t.Fatalf("status = %d (%q), expected %d", apiErr.Status, apiErr.Message, status)
	}
}

func TestFollowingValidation(t *testing.T) {
	me := uuid.New()
	cases := []struct {
		name  string
		query string
		me    *uuid.UUID
		want  int
	}{
		{"anonymous", "", nil, http.StatusUnauthorized},
		{"limit zero", "?limit=0", &me, http.StatusBadRequest},
		{"limit too big", "?limit=101", &me, http.StatusBadRequest},
		{"limit not a number", "?limit=abc", &me, http.StatusBadRequest},
		{"bad cursor", "?cursor=invalid!", &me, http.StatusBadRequest},
		{"empty cursor", "?cursor=", &me, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := &fakeStore{}
			h := &Feed{Store: fs}
			err := h.Following(httptest.NewRecorder(), newRequest(tc.query, tc.me))
			wantStatus(t, err, tc.want)
			if fs.called {
				t.Fatal("store was called for an invalid request")
			}
		})
	}
}

func TestFollowingStoreError(t *testing.T) {
	me := uuid.New()
	h := &Feed{Store: &fakeStore{err: errors.New("boom")}}
	err := h.Following(httptest.NewRecorder(), newRequest("", &me))
	wantStatus(t, err, http.StatusInternalServerError)
}

func TestFollowingEmptyFeed(t *testing.T) {
	me := uuid.New()
	fs := &fakeStore{}
	h := &Feed{Store: fs}
	rec := httptest.NewRecorder()
	if err := h.Following(rec, newRequest("", &me)); err != nil {
		t.Fatalf("Following: %v", err)
	}
	if fs.limit != 21 {
		t.Fatalf("store limit = %d, want default 20 + 1", fs.limit)
	}
	if body := rec.Body.String(); body != `{"items":[],"next_cursor":null}` {
		t.Fatalf("body = %s", body)
	}
}

func TestFollowingPagination(t *testing.T) {
	me := uuid.New()
	base := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	rows := make([]store.PostRow, 3)
	for i := range rows {
		rows[i] = store.PostRow{ID: uuid.New(), CreatedAt: base.Add(-time.Duration(i) * time.Hour), AuthorID: uuid.New()}
	}
	fs := &fakeStore{rows: rows}
	h := &Feed{Store: fs}

	rec := httptest.NewRecorder()
	if err := h.Following(rec, newRequest("?limit=2", &me)); err != nil {
		t.Fatalf("Following: %v", err)
	}
	var page schemas.PostPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].ID != rows[0].ID || page.Items[1].ID != rows[1].ID {
		t.Fatalf("unexpected items: %+v", page.Items)
	}
	if page.Items[0].Media == nil {
		t.Fatal("media must be an empty array, not null")
	}
	if page.NextCursor == nil {
		t.Fatal("missing next_cursor")
	}
	c, err := store.DecodeCursor(*page.NextCursor)
	if err != nil || c.ID != rows[1].ID || !c.CreatedAt.Equal(rows[1].CreatedAt) {
		t.Fatalf("cursor = %+v, %v; want last item of the page", c, err)
	}

	rec = httptest.NewRecorder()
	if err := h.Following(rec, newRequest("?limit=2&cursor="+url.QueryEscape(*page.NextCursor), &me)); err != nil {
		t.Fatalf("Following: %v", err)
	}
	if fs.after == nil || fs.after.ID != rows[1].ID {
		t.Fatalf("store got cursor %+v", fs.after)
	}
}
