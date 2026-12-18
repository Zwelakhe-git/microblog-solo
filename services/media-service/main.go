package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"media_service/internal/apperr"
	"media_service/internal/config"
	"media_service/internal/database"
	"media_service/internal/handlers"
	"media_service/internal/httpx"
	"media_service/internal/middleware"
	"media_service/internal/storage"
	"media_service/internal/store"

	_ "github.com/joho/godotenv/autoload"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			switch a.Key {
			case slog.TimeKey:
				a.Key = "timestamp"
				a.Value = slog.StringValue(a.Value.Time().UTC().Format("2006-01-02T15:04:05.000Z"))
			case slog.LevelKey:
				if lvl, ok := a.Value.Any().(slog.Level); ok {
					a.Value = slog.StringValue(strings.ToLower(lvl.String()))
				}
			}
			return a
		},
	})))

	if err := run(); err != nil {
		slog.Error("media-service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	startCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := database.Connect(startCtx)
	if err != nil {
		return err
	}
	defer pool.Close()
	slog.Info("connected to postgres")

	objects, err := storage.NewMinio(startCtx, cfg.MinioEndpoint, cfg.MinioUser, cfg.MinioPassword, cfg.MinioBucket, cfg.MinioSSL)
	if err != nil {
		return err
	}
	slog.Info("connected to minio", "bucket", cfg.MinioBucket)

	auth, err := middleware.NewAuth(cfg.AuthURL)
	if err != nil {
		return err
	}

	files := store.New(pool)
	h := &handlers.Handlers{Files: files, Objects: objects, PublicURL: cfg.PublicURL}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := files.Ping(ctx); err != nil {
			http.Error(w, "postgres unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := objects.Ping(ctx); err != nil {
			http.Error(w, "minio unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	// публичные (через gateway)
	mux.Handle("POST /api/v1/media", auth.RequireAuth(httpx.Adapt(h.Upload)))
	mux.Handle("GET /api/v1/media/{mediaId}/url", auth.RequireAuth(httpx.Adapt(h.GetURL)))
	mux.Handle("GET /api/v1/media/{mediaId}/file", httpx.Adapt(h.GetFile))
	mux.Handle("DELETE /api/v1/media/{mediaId}", auth.RequireAuth(httpx.Adapt(h.Delete)))

	mux.Handle("POST /internal/avatars", httpx.Adapt(h.SetAvatar))
	mux.Handle("POST /internal/attachments", httpx.Adapt(h.AttachToPost))
	mux.Handle("POST /internal/urls", httpx.Adapt(h.URLs))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, apperr.NotFound("route not found"))
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           middleware.Logger(mux),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, os.Interrupt)
	select {
	case err := <-errCh:
		return err
	case <-quit:
	}

	slog.Info("shutting down")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	return srv.Shutdown(shutdownCtx)
}
