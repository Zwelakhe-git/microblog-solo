package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"notification_service/internal/reqctx"

	"github.com/google/uuid"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap нужен http.ResponseController (например, для Flush при отдаче файла).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

var skipLog = map[string]bool{"/health": true, "/ready": true}

// Logger кладёт в контекст Holder с trace_id (из X-Trace-Id gateway или новый)
// и пишет одну JSON-строку на запрос.
func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if skipLog[r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		traceID := r.Header.Get("X-Trace-Id")
		if traceID == "" {
			traceID = uuid.NewString()
		}
		ctx, h := reqctx.New(r.Context())
		h.TraceID = traceID

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r.WithContext(ctx))

		level := slog.LevelInfo
		if rec.status >= 500 {
			level = slog.LevelWarn
		}
		var errText any
		if h.Err != nil {
			errText = h.Err.Error()
		}
		slog.Log(r.Context(), level, "http request",
			"trace_id", traceID,
			"method", r.Method,
			"path", r.URL.Path,
			"status_code", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"user_id", h.UserID,
			"error", errText,
		)
	})
}
