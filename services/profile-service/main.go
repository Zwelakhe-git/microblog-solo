package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"profile_service/internal/config"
	"profile_service/internal/database"
	"profile_service/internal/handlers"
	"profile_service/internal/httpx"
	"profile_service/internal/middleware"
	"profile_service/internal/redisdb"
	"strings"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) > 0 {
				return a
			}
			switch a.Key {
			case slog.TimeKey:
				t := a.Value.Time()
				a.Key = "timestamp"
				a.Value = slog.StringValue(t.Format("2006-01-02T15:04:05.000Z07:00"))
			case slog.LevelKey:
				if lvl, ok := a.Value.Any().(slog.Level); ok {
					a.Value = slog.StringValue(strings.ToLower(lvl.String()))
				}
			}
			return a
		},
	}))
	slog.SetDefault(logger)
	ctx := context.Background()
	port := os.Getenv("APP_PORT")

	if port == "" {
		port = "8081"
	}
	if err := database.Connect(ctx); err != nil {
		log.Fatal(err)
	}
	slog.Info("connected to postgres")
	if err := redisdb.Connect(ctx); err != nil {
		log.Fatal(err)
	}
	slog.Info("connected to redis")
	os.MkdirAll(filepath.Join(config.UploadsDir, "avatars"), 0755)

	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		if database.Pool == nil {
			http.Error(w, "service not connected to postgres", http.StatusServiceUnavailable)
			return
		}
		if redisdb.RedisCli == nil {
			http.Error(w, "service not connected to redis", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	mux.Handle("GET /api/v1/users/{userId}", httpx.Adapt(handlers.GetUser))
	mux.Handle("PATCH /api/v1/users/me", middleware.RequireAuth(httpx.Adapt(handlers.EditProfile)))
	mux.Handle("PUT /api/v1/users/me/avatar", middleware.RequireAuth(httpx.Adapt(handlers.UploadAvatar)))
	mux.Handle("DELETE /api/v1/users/me", middleware.RequireAuth(httpx.Adapt(handlers.DeleteAccount)))
	mux.Handle("GET /api/v1/users/{userId}/followers", httpx.Adapt(handlers.ListFollowers))
	mux.Handle("GET /api/v1/users/{userId}/following", httpx.Adapt(handlers.ListFollowing))
	mux.Handle("PUT /api/v1/users/{userId}/follow", middleware.RequireAuth(httpx.Adapt(handlers.Follow)))
	mux.Handle("DELETE /api/v1/users/{userId}/follow", middleware.RequireAuth(httpx.Adapt(handlers.Unfollow)))

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%s", port),
		Handler: middleware.Logger(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		slog.Info(fmt.Sprintf("Listening on port %s", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("Server failed to start", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, os.Interrupt)

	<-quit
	slog.Info("Shutting down server gracefully...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("Server forced to shutdown:", "error", err)
	}

	slog.Info("Server exited")
}
