// Package api is the portal's HTTP API (the React app calls it).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"microblog-solo/portal/internal/argocd"
	"microblog-solo/portal/internal/auth"
	"microblog-solo/portal/internal/config"
	"microblog-solo/portal/internal/github"
	"microblog-solo/portal/internal/store"
)

// The interfaces below are what the handlers need from the outside world;
// tests pass fakes, main passes the real clients.

type Git interface {
	Paths(ctx context.Context, prefix string) ([]string, error)
	Commit(ctx context.Context, message string, author github.Author, changes map[string]*string) (string, error)
}

type OAuth interface {
	AuthorizeURL(clientID, redirectURI, state string) string
	Exchange(ctx context.Context, clientID, clientSecret, code, redirectURI string) (string, error)
}

type Argo interface {
	List(ctx context.Context, selector string) ([]argocd.App, error)
	SetImageTag(ctx context.Context, app, tag string) error
	Sync(ctx context.Context, app string) error
}

type Registry interface {
	Tags(ctx context.Context, repo string) ([]string, error)
}

// ServiceSelector picks the Argo CD applications created by the Golden Path.
const ServiceSelector = "microblog-solo/kind=service"

type Server struct {
	Cfg      config.Config
	Store    *store.Store
	Git      Git
	OAuth    OAuth
	Argo     Argo
	Registry Registry
	Sessions *auth.Sessions
	Now      func() time.Time

	gitMu sync.Mutex // one Golden Path commit at a time
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/v1/auth/login", s.login)
	mux.HandleFunc("GET /api/v1/auth/callback", s.callback)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/auth/me", s.requireUser(s.me))

	mux.HandleFunc("GET /api/v1/services", s.requireUser(s.listServices))
	mux.HandleFunc("POST /api/v1/services", s.requireUser(s.createService))
	mux.HandleFunc("DELETE /api/v1/services/{name}", s.requireUser(s.deleteService))
	mux.HandleFunc("GET /api/v1/services/{name}/events", s.requireUser(s.serviceEvents))
	mux.HandleFunc("GET /api/v1/services/dashboard/stats", s.requireUser(s.stats))
	mux.HandleFunc("GET /api/v1/events", s.requireUser(s.allEvents))

	mux.HandleFunc("GET /api/v1/preview/images", s.requireUser(s.previewImages))
	mux.HandleFunc("POST /api/v1/preview/deploy", s.requireUser(s.previewDeploy))

	mux.HandleFunc("GET /api/v1/settings", s.requireUser(s.settings))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	return logRequests(mux)
}

// --- helpers ---

type ctxKey struct{}

func userFrom(r *http.Request) string { v, _ := r.Context().Value(ctxKey{}).(string); return v }

// requireUser lets a request through only with a valid session. With GitHub
// login switched off everyone is "local".
func (s *Server) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		login := "local"
		if s.Cfg.OAuthEnabled() {
			var err error
			if login, err = s.Sessions.Login(r); err != nil {
				writeError(w, http.StatusUnauthorized, "sign in first")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, login)))
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError uses FastAPI's {"detail": "..."} shape, same as the team portal.
func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON body")
	}
	return nil
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
	})
}
