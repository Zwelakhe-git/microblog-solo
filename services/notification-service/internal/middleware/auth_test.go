package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"notification_service/internal/reqctx"

	"github.com/google/uuid"
)

// fakeAuth поднимает поддельный auth-service, который на /internal/session
// отвечает заданным статусом и телом. calls считает обращения к нему,
// gotAuth запоминает пришедший заголовок Authorization.
type fakeAuth struct {
	srv     *httptest.Server
	calls   atomic.Int32
	gotAuth atomic.Value
}

func newFakeAuth(t *testing.T, status int, body string) *fakeAuth {
	t.Helper()
	f := &fakeAuth{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		f.gotAuth.Store(r.Header.Get("Authorization"))
		if r.Method != http.MethodGet || r.URL.Path != "/internal/session" {
			t.Errorf("auth получил %s %s, ожидали GET /internal/session", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func mustNewAuth(t *testing.T, baseURL string) *Auth {
	t.Helper()
	a, err := NewAuth(baseURL)
	if err != nil || a == nil {
		t.Fatalf("NewAuth(%q) = %v, %v", baseURL, a, err)
	}
	return a
}

type result struct {
	rec    *httptest.ResponseRecorder
	called bool
	userID *uuid.UUID
}

// run прогоняет запрос через RequireAuth. Holder кладём в контекст сами —
// в сервисе это делает Logger, который стоит перед всеми обработчиками.
func run(t *testing.T, a *Auth, authHeader string) result {
	t.Helper()
	var res result
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res.called = true
		res.userID = reqctx.UserID(r.Context())
	})

	r := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	if authHeader != "" {
		r.Header.Set("Authorization", authHeader)
	}
	ctx, _ := reqctx.New(r.Context())
	res.rec = httptest.NewRecorder()
	a.RequireAuth(next).ServeHTTP(res.rec, r.WithContext(ctx))
	return res
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("тело не JSON: %q", rec.Body.String())
	}
	return body.Error.Code
}

// ---------- NewAuth ----------

func TestNewAuth_RejectsBadURL(t *testing.T) {
	cases := map[string]string{
		"пустая строка (переменная не задана)": "",
		"нет схемы": "auth-service:8082",
		"не http":   "ftp://auth-service:8082",
		"нет хоста": "http://",
	}
	for name, u := range cases {
		t.Run(name, func(t *testing.T) {
			a, err := NewAuth(u)
			if err == nil {
				t.Fatalf("NewAuth(%q) без ошибки (a=%v): сервис стартует и упадёт на первом запросе", u, a)
			}
		})
	}
}

func TestNewAuth_BuildsSessionURL(t *testing.T) {
	for _, base := range []string{"http://auth:8082", "http://auth:8082/"} {
		a := mustNewAuth(t, base)
		if a.sessionURL != "http://auth:8082/internal/session" {
			t.Errorf("NewAuth(%q).sessionURL = %q", base, a.sessionURL)
		}
	}
}

// ---------- RequireAuth ----------

func TestRequireAuth_NoTokenDoesNotCallAuth(t *testing.T) {
	f := newFakeAuth(t, http.StatusOK, `{"user_id":"`+uuid.NewString()+`"}`)
	a := mustNewAuth(t, f.srv.URL)

	for _, h := range []string{"", "Basic dXNlcjpwYXNz", "Bearer ", "Bearerabc"} {
		t.Run(h, func(t *testing.T) {
			res := run(t, a, h)
			if res.called {
				t.Fatal("запрос дошёл до обработчика без токена")
			}
			if res.rec.Code != http.StatusUnauthorized || errorCode(t, res.rec) != "UNAUTHENTICATED" {
				t.Fatalf("статус %d, тело %s", res.rec.Code, res.rec.Body.String())
			}
		})
	}
	if n := f.calls.Load(); n != 0 {
		t.Errorf("auth вызван %d раз: без токена ходить в сеть не нужно", n)
	}
}

func TestRequireAuth_ValidSession(t *testing.T) {
	id := uuid.New()
	f := newFakeAuth(t, http.StatusOK, `{"user_id":"`+id.String()+`"}`)
	a := mustNewAuth(t, f.srv.URL)

	res := run(t, a, "Bearer my-token")

	if !res.called {
		t.Fatalf("запрос не дошёл до обработчика: статус %d, тело %s", res.rec.Code, res.rec.Body.String())
	}
	if res.userID == nil || *res.userID != id {
		t.Errorf("reqctx.UserId = %v, ожидали %v", res.userID, id)
	}
	if got, _ := f.gotAuth.Load().(string); got != "Bearer my-token" {
		t.Errorf("в auth ушёл заголовок %q", got)
	}
}

func TestRequireAuth_MapsAuthResponses(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantCode   string
	}{
		{"токен невалиден или отозван", http.StatusUnauthorized, `{}`, http.StatusUnauthorized, "UNAUTHENTICATED"},
		{"аккаунт заблокирован", http.StatusForbidden, `{}`, http.StatusForbidden, "FORBIDDEN"},
		{"у auth недоступна БД", http.StatusServiceUnavailable, `{}`, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE"},
		{"auth упал с 500", http.StatusInternalServerError, `{}`, http.StatusInternalServerError, "INTERNAL_ERROR"},
		{"200, но не JSON", http.StatusOK, `garbage`, http.StatusInternalServerError, "INTERNAL_ERROR"},
		{"200, но пустой user_id", http.StatusOK, `{"user_id":"00000000-0000-0000-0000-000000000000"}`, http.StatusInternalServerError, "INTERNAL_ERROR"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeAuth(t, c.status, c.body)
			res := run(t, mustNewAuth(t, f.srv.URL), "Bearer tok")

			if res.called {
				t.Fatal("запрос дошёл до обработчика")
			}
			if res.rec.Code != c.wantStatus || errorCode(t, res.rec) != c.wantCode {
				t.Fatalf("получили %d %s, ожидали %d %s",
					res.rec.Code, errorCode(t, res.rec), c.wantStatus, c.wantCode)
			}
		})
	}
}

func TestRequireAuth_AuthDown(t *testing.T) {
	f := newFakeAuth(t, http.StatusOK, `{}`)
	a := mustNewAuth(t, f.srv.URL)
	f.srv.Close() // auth-service «упал»

	res := run(t, a, "Bearer tok")
	if res.called || res.rec.Code != http.StatusServiceUnavailable || errorCode(t, res.rec) != "DEPENDENCY_UNAVAILABLE" {
		t.Fatalf("статус %d, тело %s", res.rec.Code, res.rec.Body.String())
	}
}

func TestRequireAuth_AuthTooSlow(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)

	start := time.Now()
	res := run(t, mustNewAuth(t, slow.URL), "Bearer tok")

	if res.rec.Code != http.StatusServiceUnavailable {
		t.Errorf("статус %d, ожидали 503", res.rec.Code)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("ждали ответа auth %v: таймаут клиента не работает", d)
	}
}
