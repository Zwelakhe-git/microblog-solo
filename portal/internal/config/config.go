// Package config reads the portal's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	Port      string // port the portal listens on
	PublicURL string // address people open in the browser, used for the GitHub login callback
	DataDir   string // where state.json (services + events) is kept

	// GitHub: where the Golden Path commits new services.
	GitHubAPI    string // https://api.github.com (changed only in tests)
	GitHubWeb    string // https://github.com
	GitHubRepo   string // owner/name
	GitHubBranch string
	GitHubToken  string // personal access token with "Contents: read and write"

	// GitHub login. Empty client id = login switched off, everyone is "local".
	OAuthClientID     string
	OAuthClientSecret string
	AllowedUsers      []string // empty = any GitHub user may sign in
	SessionSecret     string

	ArgoURL       string // Argo CD API as the portal reaches it
	ArgoPublicURL string // Argo CD UI for links in the browser
	ArgoToken     string

	RegistryURL   string // registry API as the portal reaches it
	ImageRegistry string // registry host written into image names

	Domain       string // services get <name>.<Domain> as their address
	PollInterval time.Duration
	Location     *time.Location // for "deploys per weekday"
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func Load() (Config, error) {
	c := Config{
		Port:              env("PORT", "8090"),
		PublicURL:         strings.TrimSuffix(env("PUBLIC_URL", "http://localhost:8090"), "/"),
		DataDir:           env("DATA_DIR", "./data"),
		GitHubAPI:         strings.TrimSuffix(env("GITHUB_API_URL", "https://api.github.com"), "/"),
		GitHubWeb:         strings.TrimSuffix(env("GITHUB_WEB_URL", "https://github.com"), "/"),
		GitHubRepo:        env("GITHUB_REPO", ""),
		GitHubBranch:      env("GITHUB_BRANCH", "main"),
		GitHubToken:       env("GITHUB_TOKEN", ""),
		OAuthClientID:     env("GITHUB_OAUTH_CLIENT_ID", ""),
		OAuthClientSecret: env("GITHUB_OAUTH_CLIENT_SECRET", ""),
		SessionSecret:     env("SESSION_SECRET", ""),
		ArgoURL:           strings.TrimSuffix(env("ARGOCD_URL", "http://argocd-server.argocd.svc.cluster.local"), "/"),
		ArgoPublicURL:     strings.TrimSuffix(env("ARGOCD_PUBLIC_URL", "http://argocd.127.0.0.1.sslip.io"), "/"),
		ArgoToken:         env("ARGOCD_TOKEN", ""),
		RegistryURL:       strings.TrimSuffix(env("REGISTRY_URL", "http://k3d-microblog-registry:5000"), "/"),
		ImageRegistry:     env("IMAGE_REGISTRY", "k3d-microblog-registry:5050"),
		Domain:            env("DOMAIN", "127.0.0.1.sslip.io"),
	}
	for _, u := range strings.Split(env("ALLOWED_USERS", ""), ",") {
		if u = strings.TrimSpace(u); u != "" {
			c.AllowedUsers = append(c.AllowedUsers, strings.ToLower(u))
		}
	}

	var err error
	if c.PollInterval, err = time.ParseDuration(env("POLL_INTERVAL", "15s")); err != nil {
		return c, fmt.Errorf("POLL_INTERVAL: %w", err)
	}
	if c.Location, err = time.LoadLocation(env("TZ", "UTC")); err != nil {
		return c, fmt.Errorf("TZ: %w", err)
	}

	var missing []string
	if c.GitHubRepo == "" {
		missing = append(missing, "GITHUB_REPO")
	} else if _, _, ok := strings.Cut(c.GitHubRepo, "/"); !ok {
		return c, errors.New("GITHUB_REPO must look like owner/name")
	}
	if c.GitHubToken == "" {
		missing = append(missing, "GITHUB_TOKEN")
	}
	if c.OAuthEnabled() && c.OAuthClientSecret == "" {
		missing = append(missing, "GITHUB_OAUTH_CLIENT_SECRET")
	}
	if c.OAuthEnabled() && len(c.SessionSecret) < 16 {
		missing = append(missing, "SESSION_SECRET (16+ characters)")
	}
	if len(missing) > 0 {
		return c, fmt.Errorf("missing env: %s", strings.Join(missing, ", "))
	}
	return c, nil
}

func (c Config) OAuthEnabled() bool { return c.OAuthClientID != "" }

// RepoURL is the clone address Argo CD reads the repository from.
func (c Config) RepoURL() string { return c.GitHubWeb + "/" + c.GitHubRepo + ".git" }
