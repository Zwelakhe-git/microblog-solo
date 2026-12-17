package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"profile_service/internal/apperr"
	"profile_service/internal/reqctx"

	"github.com/google/uuid"
)

// Эти тесты проверяют проверки входных данных, которые обработчик делает
// ДО обращения к БД. Если обработчик дойдёт до store, тест упадёт с паникой
// (database.Pool == nil) — значит, проверка стоит не на своём месте.

// newRequest собирает запрос с параметром пути {userId} и, если me != nil,
// с аутентифицированным пользователем в контексте (как после RequireAuth).
func newRequest(method, target, body, pathUserID string, me *uuid.UUID) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if pathUserID != "" {
		r.SetPathValue("userId", pathUserID)
	}
	ctx, h := reqctx.New(r.Context())
	h.UserID = me
	return r.WithContext(ctx)
}

func wantStatus(t *testing.T, err error, status int) {
	t.Helper()
	var apiErr *apperr.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("ожидали *apperr.APIError со статусом %d, получили %v", status, err)
	}
	if apiErr.Status != status {
		t.Fatalf("статус = %d (%q), ожидали %d", apiErr.Status, apiErr.Message, status)
	}
}

func TestHandlers_RejectBadInputBeforeDB(t *testing.T) {
	me := uuid.New()
	other := uuid.New().String()

	cases := []struct {
		name    string
		handler func(http.ResponseWriter, *http.Request) error
		req     *http.Request
	}{
		{"GetUser: id не UUID", GetUser,
			newRequest(http.MethodGet, "/api/v1/users/abc", "", "abc", nil)},

		{"ListFollowers: id не UUID", ListFollowers,
			newRequest(http.MethodGet, "/api/v1/users/abc/followers", "", "abc", nil)},
		{"ListFollowers: limit=0", ListFollowers,
			newRequest(http.MethodGet, "/api/v1/users/x/followers?limit=0", "", other, nil)},
		{"ListFollowers: limit=abc", ListFollowers,
			newRequest(http.MethodGet, "/api/v1/users/x/followers?limit=abc", "", other, nil)},

		{"ListFollowing: id не UUID", ListFollowing,
			newRequest(http.MethodGet, "/api/v1/users/abc/following", "", "abc", nil)},
		{"ListFollowing: limit=101", ListFollowing,
			newRequest(http.MethodGet, "/api/v1/users/x/following?limit=101", "", other, nil)},

		{"Follow: id не UUID", Follow,
			newRequest(http.MethodPut, "/api/v1/users/abc/follow", "", "abc", &me)},
		{"Follow: подписка на себя", Follow,
			newRequest(http.MethodPut, "/api/v1/users/me/follow", "", me.String(), &me)},
		{"Unfollow: id не UUID", Unfollow,
			newRequest(http.MethodDelete, "/api/v1/users/abc/follow", "", "abc", &me)},

		{"EditProfile: невалидный JSON", EditProfile,
			newRequest(http.MethodPatch, "/api/v1/users/me", "{", "", &me)},
		{"UploadAvatar: невалидный JSON", UploadAvatar,
			newRequest(http.MethodPut, "/api/v1/users/me/avatar", "{", "", &me)},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.handler(httptest.NewRecorder(), c.req)
			wantStatus(t, err, http.StatusBadRequest)
		})
	}
}
