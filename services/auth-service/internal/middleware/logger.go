package middleware

import (
	"auth_service/internal/reqctx"
	"log/slog"
	"net/http"
	"time"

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

var skipLog = map[string]bool{"/health": true, "/ready": true}


func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request){
		if skipLog[r.URL.Path] {
			next.ServeHTTP(w,r)
			return
		}
		start := time.Now()
		traceId := r.Header.Get("X-Trace-Id")
		if traceId == "" {
			traceId = uuid.New().String()
		}

		rec := &statusRecorder{ ResponseWriter: w, status: http.StatusOK }
		ctx, h := reqctx.New(r.Context())
		h.TraceId = traceId
		next.ServeHTTP(rec, r.WithContext(ctx))

		level := slog.LevelInfo

		if rec.status >= 500 {
			level = slog.LevelWarn
		}
		args := []any{
            "trace_id", h.TraceId,
            "method", r.Method,
            "path", r.URL.Path,
            "status_code", rec.status,
            "duration_ms", time.Since(start).Milliseconds(),
            "user_id", h.UserID,
        }
		
        if h.Err != nil {
            args = append(args, "error", h.Err)
        } else {
			args = append(args, "error", nil)
		}
		slog.Log(r.Context(), level, "http request", args...)
	})
}