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

	"notification_service/internal/apperr"
	"notification_service/internal/config"
	"notification_service/internal/database"
	"notification_service/internal/events"
	"notification_service/internal/handlers"
	"notification_service/internal/httpx"
	"notification_service/internal/middleware"
	"notification_service/internal/mq"
	"notification_service/internal/store"

	_ "github.com/joho/godotenv/autoload" // локально подхватывает .env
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
		slog.Error("notification-service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pool, err := database.Connect(startCtx)
	if err != nil {
		return err
	}
	defer pool.Close()
	slog.Info("connected to postgres")

	bus, err := mq.Dial()
	if err != nil {
		return err
	}
	defer bus.Close()
	slog.Info("connected to rabbitmq")

	notifications := store.New(pool)
	processor := &events.Processor{Store: notifications}
	consumerDone, err := bus.Serve(ctx, cfg.Queue, processor.Routes())
	if err != nil {
		return err
	}
	slog.Info("consuming events", "queue", cfg.Queue)

	auth, err := middleware.NewAuth(cfg.AuthURL)
	if err != nil {
		return err
	}
	h := &handlers.Handlers{Store: notifications}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := notifications.Ping(pingCtx); err != nil {
			http.Error(w, "postgres unavailable", http.StatusServiceUnavailable)
			return
		}
		if !bus.Alive() {
			http.Error(w, "rabbitmq unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
	mux.Handle("GET /api/v1/notifications", auth.RequireAuth(httpx.Adapt(h.List)))
	mux.Handle("PATCH /api/v1/notifications/{notificationId}", auth.RequireAuth(httpx.Adapt(h.MarkRead)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, apperr.NotFound("route not found"))
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           middleware.Logger(mux),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	serverErr := make(chan error, 1)
	go func() {
		slog.Info("listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
		slog.Info("shutting down")
	case runErr = <-serverErr:
	case runErr = <-consumerDone: // связь с RabbitMQ потеряна — пусть Kubernetes перезапустит под
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil && runErr == nil {
		runErr = err
	}
	return runErr
}
