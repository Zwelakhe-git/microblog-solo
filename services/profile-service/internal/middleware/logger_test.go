package middleware

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"profile_service/internal/reqctx"

	"github.com/google/uuid"
)

// captureLogs подменяет глобальный slog-логгер буфером на время теста.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

func lastLogLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) == 0 || len(lines[0]) == 0 {
		t.Fatal("ничего не залогировано")
	}
	var m map[string]any
	if err := json.Unmarshal(lines[len(lines)-1], &m); err != nil {
		t.Fatalf("строка лога не JSON: %s", lines[len(lines)-1])
	}
	return m
}

func TestLogger_UsesIncomingTraceId(t *testing.T) {
	buf := captureLogs(t)
	var seen string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = reqctx.TraceId(r.Context())
	})

	r := httptest.NewRequest(http.MethodGet, "/api/v1/users/x", nil)
	r.Header.Set("X-Trace-Id", "from-gateway")
	Logger(next).ServeHTTP(httptest.NewRecorder(), r)

	if seen != "from-gateway" {
		t.Errorf("обработчик видит trace_id %q, ожидали from-gateway", seen)
	}
	if got := lastLogLine(t, buf)["trace_id"]; got != "from-gateway" {
		t.Errorf("в логе trace_id = %v", got)
	}
}

func TestLogger_GeneratesTraceIdWhenMissing(t *testing.T) {
	captureLogs(t)
	var seen string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = reqctx.TraceId(r.Context())
	})
	Logger(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

	if _, err := uuid.Parse(seen); err != nil {
		t.Fatalf("сгенерированный trace_id %q не UUID", seen)
	}
}

func TestLogger_RecordsStatusUserAndError(t *testing.T) {
	buf := captureLogs(t)
	userID := uuid.New()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqctx.SetUserId(r.Context(), &userID)
		reqctx.SetError(r.Context(), errors.New("boom"))
		w.WriteHeader(http.StatusNotFound)
	})
	Logger(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/api/v1/users/me", nil))

	line := lastLogLine(t, buf)
	checks := map[string]any{
		"msg":         "http request",
		"method":      "DELETE",
		"path":        "/api/v1/users/me",
		"status_code": float64(404),
		"user_id":     userID.String(),
		"error":       "boom",
	}
	for k, want := range checks {
		if line[k] != want {
			t.Errorf("%s = %v, ожидали %v", k, line[k], want)
		}
	}
}

func TestLogger_Server5xxIsWarn(t *testing.T) {
	buf := captureLogs(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	Logger(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

	if lvl := lastLogLine(t, buf)["level"]; lvl != "WARN" {
		t.Errorf("level = %v, ожидали WARN", lvl)
	}
}

func TestLogger_SkipsProbes(t *testing.T) {
	for _, path := range []string{"/health", "/ready"} {
		t.Run(path, func(t *testing.T) {
			buf := captureLogs(t)
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true })
			Logger(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))

			if !called {
				t.Fatal("probe не дошёл до обработчика: Kubernetes решит, что под мёртв")
			}
			if buf.Len() != 0 {
				t.Errorf("probe залогирован: %s", buf.String())
			}
		})
	}
}
