package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"notification_service/internal/httpx"
	"notification_service/internal/notification"
	"notification_service/internal/reqctx"

	"github.com/google/uuid"
)

// fakeStore повторяет поведение SQL: фильтр, сортировка «новые первыми», курсор, лимит.
type fakeStore struct {
	items   []notification.Notification
	listErr error
}

func (s *fakeStore) List(_ context.Context, userID uuid.UUID, unreadOnly bool, limit int, after *notification.Cursor) ([]notification.Notification, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	var out []notification.Notification
	for _, n := range s.items {
		if n.UserID != userID || (unreadOnly && n.IsRead) {
			continue
		}
		if after != nil && !(n.CreatedAt.Before(after.CreatedAt) ||
			(n.CreatedAt.Equal(after.CreatedAt) && n.ID.String() < after.ID.String())) {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *fakeStore) CountUnread(_ context.Context, userID uuid.UUID) (int, error) {
	c := 0
	for _, n := range s.items {
		if n.UserID == userID && !n.IsRead {
			c++
		}
	}
	return c, nil
}

func (s *fakeStore) Get(_ context.Context, id uuid.UUID) (notification.Notification, error) {
	for _, n := range s.items {
		if n.ID == id {
			return n, nil
		}
	}
	return notification.Notification{}, notification.ErrNotFound
}

func (s *fakeStore) SetRead(_ context.Context, id uuid.UUID, read bool) (notification.Notification, error) {
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].IsRead = read
			return s.items[i], nil
		}
	}
	return notification.Notification{}, notification.ErrNotFound
}

// ---------- помощники ----------

var t0 = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func notif(user uuid.UUID, minutesAgo int, read bool) notification.Notification {
	return notification.Notification{
		ID: uuid.New(), UserID: user, Type: notification.TypeBanNotice,
		Text: "t", IsRead: read, CreatedAt: t0.Add(-time.Duration(minutesAgo) * time.Minute),
	}
}

func request(method, target, body string, user uuid.UUID, id string) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if id != "" {
		r.SetPathValue("notificationId", id)
	}
	ctx, _ := reqctx.New(r.Context())
	reqctx.SetUserID(ctx, user)
	return r.WithContext(ctx)
}

func serve(h httpx.HandlerFunc, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	httpx.Adapt(h)(rec, r)
	return rec
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("статус %d, ожидали %d; тело %s", rec.Code, status, rec.Body.String())
	}
}

func page(t *testing.T, rec *httptest.ResponseRecorder) Page {
	t.Helper()
	var p Page
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("тело не JSON: %s", rec.Body.String())
	}
	return p
}

// ---------- GET /api/v1/notifications ----------

func TestList_PagesNewestFirst(t *testing.T) {
	me, other := uuid.New(), uuid.New()
	a, b, c := notif(me, 1, false), notif(me, 2, true), notif(me, 3, false)
	h := &Handlers{Store: &fakeStore{items: []notification.Notification{c, notif(other, 0, false), a, b}}}

	first := page(t, serve(h.List, request(http.MethodGet, "/api/v1/notifications?limit=2", "", me, "")))
	if len(first.Items) != 2 || first.Items[0].ID != a.ID || first.Items[1].ID != b.ID {
		t.Fatalf("первая страница: %+v", first.Items)
	}
	if first.NextCursor == nil || first.UnreadCount != 2 {
		t.Fatalf("next_cursor=%v unread_count=%d", first.NextCursor, first.UnreadCount)
	}

	second := page(t, serve(h.List, request(http.MethodGet, "/api/v1/notifications?limit=2&cursor="+*first.NextCursor, "", me, "")))
	if len(second.Items) != 1 || second.Items[0].ID != c.ID || second.NextCursor != nil {
		t.Fatalf("вторая страница: %+v, next=%v", second.Items, second.NextCursor)
	}
}

func TestList_UnreadOnly(t *testing.T) {
	me := uuid.New()
	unread := notif(me, 1, false)
	h := &Handlers{Store: &fakeStore{items: []notification.Notification{unread, notif(me, 2, true)}}}

	p := page(t, serve(h.List, request(http.MethodGet, "/api/v1/notifications?unread=true", "", me, "")))
	if len(p.Items) != 1 || p.Items[0].ID != unread.ID {
		t.Fatalf("items = %+v", p.Items)
	}
}

func TestList_EmptyIsArray(t *testing.T) {
	h := &Handlers{Store: &fakeStore{}}
	rec := serve(h.List, request(http.MethodGet, "/api/v1/notifications", "", uuid.New(), ""))
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"items":[]`) || !strings.Contains(rec.Body.String(), `"next_cursor":null`) {
		t.Errorf("тело = %s", rec.Body.String())
	}
}

func TestList_BadQuery(t *testing.T) {
	h := &Handlers{Store: &fakeStore{}}
	for _, q := range []string{"limit=0", "limit=101", "limit=x", "unread=yes", "cursor=***", "cursor=" + "bm90LWEtY3Vyc29y"} {
		t.Run(q, func(t *testing.T) {
			wantStatus(t, serve(h.List, request(http.MethodGet, "/api/v1/notifications?"+q, "", uuid.New(), "")), http.StatusBadRequest)
		})
	}
}

func TestList_DBError(t *testing.T) {
	h := &Handlers{Store: &fakeStore{listErr: errors.New("db down")}}
	wantStatus(t, serve(h.List, request(http.MethodGet, "/api/v1/notifications", "", uuid.New(), "")), http.StatusInternalServerError)
}

// ---------- PATCH /api/v1/notifications/{id} ----------

func TestMarkRead(t *testing.T) {
	me := uuid.New()
	n := notif(me, 1, false)
	s := &fakeStore{items: []notification.Notification{n}}
	h := &Handlers{Store: s}

	rec := serve(h.MarkRead, request(http.MethodPatch, "/x", `{"is_read":true}`, me, n.ID.String()))
	wantStatus(t, rec, http.StatusOK)
	var item Item
	json.Unmarshal(rec.Body.Bytes(), &item)
	if !item.IsRead || !s.items[0].IsRead {
		t.Fatal("уведомление не отмечено прочитанным")
	}
}

func TestMarkRead_Errors(t *testing.T) {
	me := uuid.New()
	n := notif(me, 1, false)

	cases := []struct {
		name, id, body string
		user           uuid.UUID
		status         int
	}{
		{"id не UUID", "abc", `{"is_read":true}`, me, http.StatusBadRequest},
		{"нет is_read", n.ID.String(), `{}`, me, http.StatusBadRequest},
		{"лишнее поле", n.ID.String(), `{"is_read":true,"text":"x"}`, me, http.StatusBadRequest},
		{"нет такого", uuid.NewString(), `{"is_read":true}`, me, http.StatusNotFound},
		{"чужое", n.ID.String(), `{"is_read":true}`, uuid.New(), http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &fakeStore{items: []notification.Notification{n}}
			wantStatus(t, serve((&Handlers{Store: s}).MarkRead, request(http.MethodPatch, "/x", c.body, c.user, c.id)), c.status)
			if s.items[0].IsRead {
				t.Error("уведомление изменилось")
			}
		})
	}
}
