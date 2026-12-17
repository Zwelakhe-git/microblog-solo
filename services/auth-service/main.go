package main

import (
	"auth_service/internal/database"
	"auth_service/internal/handlers"
	"auth_service/internal/httpx"
	"auth_service/internal/middleware"
	"auth_service/internal/redisdb"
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
	ctx := context.Background()
	port := os.Getenv("APP_PORT")

	if port == "" {
		port = "8082"
	}

	if err := database.Connect(ctx); err != nil {
		log.Fatal(err)
	}
	slog.Info("connected to postgres")
	if err := redisdb.Connect(ctx); err != nil {
		log.Fatal(err)
	}
	slog.Info("connected to redis")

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

	// auth endpoints
	mux.HandleFunc("POST /api/v1/auth/register", httpx.Adapt(handlers.RegisterUser))
	mux.HandleFunc("POST /api/v1/auth/login", httpx.Adapt(handlers.Login))
	mux.Handle("POST /api/v1/auth/logout", middleware.RequireAuth(httpx.Adapt(handlers.Logout)))
	mux.Handle("GET /internal/session", middleware.RequireAuth(httpx.Adapt(handlers.ValidateSession)))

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
