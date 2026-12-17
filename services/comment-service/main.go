package main

import (
	"comment_service/internal/auth"
	"comment_service/internal/database"
	"comment_service/internal/handlers"
	"comment_service/internal/httpx"
	"comment_service/internal/middleware"
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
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

	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "8084"
	}

	validator, err := auth.NewValidator(os.Getenv("AUTH_SERVICE_URL"))
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	if err := database.Connect(ctx); err != nil {
		log.Fatal(err)
	}
	slog.Info("connected to postgres")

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
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	mux.Handle("GET /api/v1/posts/{postId}/comments", middleware.OptionalAuth(validator, httpx.Adapt(handlers.ListComments)))
	mux.Handle("POST /api/v1/posts/{postId}/comments", middleware.RequireAuth(validator, httpx.Adapt(handlers.CreateComment)))
	mux.Handle("PATCH /api/v1/comments/{commentId}", middleware.RequireAuth(validator, httpx.Adapt(handlers.UpdateComment)))
	mux.Handle("DELETE /api/v1/comments/{commentId}", middleware.RequireAuth(validator, httpx.Adapt(handlers.DeleteComment)))
	mux.Handle("GET /api/v1/comments/{commentId}/replies", middleware.OptionalAuth(validator, httpx.Adapt(handlers.ListReplies)))
	mux.Handle("PUT /api/v1/comments/{commentId}/like", middleware.RequireAuth(validator, httpx.Adapt(handlers.LikeComment)))
	mux.Handle("DELETE /api/v1/comments/{commentId}/like", middleware.RequireAuth(validator, httpx.Adapt(handlers.UnlikeComment)))

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%s", port),
		Handler:           middleware.Logger(mux),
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

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("Server forced to shutdown", "error", err)
	}
	database.Close()

	slog.Info("Server exited")
}
