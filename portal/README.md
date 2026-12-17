# Developer portal

Go server (`main.go`, `internal/`) + React app (`web/`). In the cluster both
come in one image: the Dockerfile builds the React app and embeds it into the
Go binary.

## Packages

| Package | What it does |
|---|---|
| `internal/golden` | The Golden Path: `template/` is copied into the repo for every new service |
| `internal/github` | Commits through the GitHub API (no git on disk), GitHub login |
| `internal/argocd` | Reads application status, pins an image tag, starts a sync |
| `internal/registry` | Lists image tags in the registry |
| `internal/store` | Services and events in `state.json` |
| `internal/auth` | Signed session cookie |
| `internal/api` | HTTP handlers and the Argo CD watcher |

## API

| Method | Path | |
|---|---|---|
| GET | `/api/v1/auth/login`, `/auth/callback` | GitHub login |
| POST | `/api/v1/auth/logout` | |
| GET | `/api/v1/auth/me` | who is signed in |
| GET | `/api/v1/services` | catalog with Argo CD status |
| POST | `/api/v1/services` | `{"service_name": "feed-service"}` → Golden Path commit |
| DELETE | `/api/v1/services/{name}` | removes its files in one commit |
| GET | `/api/v1/services/{name}/events` | |
| GET | `/api/v1/services/dashboard/stats` | dashboard numbers |
| GET | `/api/v1/events` | latest 100 events |
| GET | `/api/v1/preview/images` | registry tags per service |
| POST | `/api/v1/preview/deploy` | `{"service": "...", "tag": "..."}` |
| GET | `/api/v1/settings` | |

Errors are `{"detail": "..."}`.

## Develop on your PC

The cluster must be running (`platform/bootstrap.sh`), because the portal
talks to Argo CD and the registry. In WSL, from this folder:

```bash
set -a; source <(tr -d '\r' < ../.env); set +a
export ARGOCD_URL=http://argocd.127.0.0.1.sslip.io
export ARGOCD_TOKEN=$(kubectl -n platform get secret portal-secrets -o jsonpath='{.data.ARGOCD_TOKEN}' | base64 -d)
export REGISTRY_URL=http://localhost:5050
export PUBLIC_URL=http://localhost:5173
go run .                      # API on :8090
```

In a second terminal:

```bash
cd web
npm install
npm run dev                   # UI on http://localhost:5173, /api goes to :8090
```

With GitHub login on, add `http://localhost:5173/api/v1/auth/callback` as
the callback URL of your OAuth app (or leave the OAuth variables empty).

Tests: `go test ./...` (no network needed: GitHub, Argo CD and the registry are faked).
