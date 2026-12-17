package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"profile_service/internal/auth"
	"profile_service/internal/redisdb"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func setupRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr := miniredis.RunT(t)
	cli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	old := redisdb.RedisCli
	redisdb.RedisCli = cli
	t.Cleanup(func() {
		cli.Close()
		redisdb.RedisCli = old
	})
	return mr
}

// runAuth прогоняет запрос через RequireAuth и сообщает, дошёл ли он до обработчика.
func runAuth(t *testing.T, authHeader string) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })

	r := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	if authHeader != "" {
		r.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	RequireAuth(next).ServeHTTP(rec, r)
	return rec, called
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("тело не JSON: %s", rec.Body.String())
	}
	return body.Error.Code
}

func TestRequireAuth_RejectsMissingOrBadToken(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")

	cases := map[string]string{
		"нет заголовка":    "",
		"другая схема":     "Basic dXNlcjpwYXNz",
		"пустой Bearer":    "Bearer ",
		"мусор вместо JWT": "Bearer garbage",
		"без пробела":      "Bearerabc",
	}
	for name, header := range cases {
		t.Run(name, func(t *testing.T) {
			rec, called := runAuth(t, header)
			if called {
				t.Fatal("запрос дошёл до обработчика без валидного токена")
			}
			if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "UNAUTHENTICATED" {
				t.Fatalf("статус %d, тело %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestRequireAuth_TokenSignedWithOtherSecret(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret-of-auth-service")
	tok, _, _ := auth.CreateToken(uuid.New())

	t.Setenv("JWT_SECRET", "другой-секрет")
	rec, called := runAuth(t, "Bearer "+tok)
	if called || rec.Code != http.StatusUnauthorized {
		t.Fatalf("токен с чужой подписью принят: статус %d", rec.Code)
	}
}

func TestRequireAuth_LoggedOutToken(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	setupRedis(t)

	tok, _, _ := auth.CreateToken(uuid.New())
	if err := auth.InvalidateToken(context.Background(), tok); err != nil {
		t.Fatalf("InvalidateToken: %v", err)
	}

	rec, called := runAuth(t, "Bearer "+tok)
	if called || rec.Code != http.StatusUnauthorized {
		t.Fatalf("токен после logout принят: статус %d", rec.Code)
	}
}

func TestRequireAuth_RedisDown(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	mr := setupRedis(t)
	mr.Close()

	tok, _, _ := auth.CreateToken(uuid.New())
	rec, called := runAuth(t, "Bearer "+tok)
	if called {
		t.Fatal("при недоступном Redis запрос не должен проходить")
	}
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "DEPENDENCY_UNAVAILABLE" {
		t.Fatalf("статус %d, тело %s", rec.Code, rec.Body.String())
	}
}

// Успешный путь (валидный токен, активный пользователь) требует БД —
// он покрыт интеграционными тестами store и ручной проверкой.
