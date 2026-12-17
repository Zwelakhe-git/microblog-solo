// Developer portal for microblog-solo: creates services through the Golden
// Path and shows what Argo CD deployed.
package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // TZ works in a minimal container image too

	"microblog-solo/portal/internal/api"
	"microblog-solo/portal/internal/argocd"
	"microblog-solo/portal/internal/auth"
	"microblog-solo/portal/internal/config"
	"microblog-solo/portal/internal/github"
	"microblog-solo/portal/internal/registry"
	"microblog-solo/portal/internal/store"
)

// The React app, built by `npm run build` in web/ (the Dockerfile does it).
//
//go:embed all:web/dist
var webDist embed.FS

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		slog.Error("store", "err", err)
		os.Exit(1)
	}
	gh := github.New(cfg.GitHubAPI, cfg.GitHubWeb, cfg.GitHubRepo, cfg.GitHubBranch, cfg.GitHubToken)

	srv := &api.Server{
		Cfg:      cfg,
		Store:    st,
		Git:      gh,
		OAuth:    gh,
		Argo:     argocd.New(cfg.ArgoURL, cfg.ArgoToken),
		Registry: registry.New(cfg.RegistryURL),
		Sessions: &auth.Sessions{Secret: []byte(cfg.SessionSecret), Secure: strings.HasPrefix(cfg.PublicURL, "https://")},
	}

	routes := srv.Routes()
	mux := http.NewServeMux()
	mux.Handle("/api/", routes)
	mux.Handle("/health", routes)
	mux.Handle("/", spa())

	httpSrv := &http.Server{Addr: ":" + cfg.Port, Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	watchStop := make(chan struct{})
	go srv.Watch(watchStop)

	go func() {
		slog.Info("portal listening", "port", cfg.Port, "repo", cfg.GitHubRepo, "login", cfg.OAuthEnabled())
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	close(watchStop)
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdown)
}

// spa serves the built React app. Unknown paths get index.html, so that
// reloading /services or /create works (React Router draws those pages).
func spa() http.Handler {
	dist, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if f, err := dist.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") { // file names contain a hash, safe to cache
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "The UI is not built. For development run `npm run dev` in portal/web and open http://localhost:5173.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}
