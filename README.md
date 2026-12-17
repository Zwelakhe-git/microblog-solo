# microblog-solo

A one-person copy of the team Microblog project, platform included. Part one
is the **developer portal**: an Internal Developer Platform that creates
microservices through a "Golden Path" and deploys them with GitOps.

```
 you ──► portal ──commit──► GitHub ◄──watches── Argo CD ──deploys──► k3d cluster
            ▲                                       │                    ▲
            └──────────── status, health ───────────┘     images from ───┘
                                                          local registry
                                                          (platform/build.sh)
```

## What is where

| Path | |
|---|---|
| `portal/` | the portal: Go API + React UI ([portal/README.md](portal/README.md)) |
| `services/` | microservices; the portal adds `services/<name>/` |
| `charts/service/` | one Helm chart for every service |
| `deploy/apps/` | one Argo CD Application per service (the portal adds/removes files) |
| `deploy/values/` | per-service Helm values: image, address, env |
| `platform/` | scripts that set up the cluster, Argo CD and registry |

## How the pieces fit

1. **Create Service** in the portal renders `portal/internal/golden/template/`
   and commits it through the GitHub API: Go code, a values file, an Argo CD Application.
2. Argo CD's **root** application watches `deploy/apps/`. It sees the new file
   and creates the service's Application, which renders `charts/service` with
   the service's values file and applies it to the cluster.
3. `./platform/build.sh <name>` builds the image and pushes it to the local
   registry. The pod starts, Argo CD reports **Healthy**, the portal records
   "time to first deploy".
4. Every build also pushes a fixed tag (`20261217-1604-abc1234`). **Preview
   Builds** pins a service to one of them (a Helm parameter on its Application).
5. **Delete** removes the service's files in one commit. Argo CD prunes the
   Application, and its finalizer deletes the Deployment, Service and Ingress.

Nobody runs `kubectl apply` for services: Git is the source of truth (GitOps).

## Requirements

Windows with WSL2 (Ubuntu), and inside WSL:

- Docker: Docker Desktop with *WSL integration* on, or Docker Engine
- [k3d](https://k3d.io): `curl -s https://raw.githubusercontent.com/k3d-io/k3d/main/install.sh | bash`
- kubectl: `sudo snap install kubectl --classic` (or see kubernetes.io)
- git, curl, python3 (already in Ubuntu)

Go and Node are only needed to work on the portal itself; images build in Docker.

## First start

1. Create the GitHub repository `microblog-solo` (empty) and push this folder:
   ```bash
   git init -b main
   git add -A
   git add --chmod=+x platform/*.sh      # Windows has no "executable" flag; store it in Git
   git commit -m "chore: platform and developer portal"
   git remote add origin https://github.com/Zwelakhe-git/microblog-solo.git
   git push -u origin main
   ```
   Another name or account? Change `repoURL` in `deploy/apps/portal.yaml` first.
2. `cp .env.example .env` and fill in `GITHUB_TOKEN` (instructions inside).
3. In WSL, from the repo folder: `./platform/bootstrap.sh`
   (first run: ~5 minutes; it prints the Argo CD password at the end).
4. Open http://portal.127.0.0.1.sslip.io and create a service.
5. `git pull`, then `./platform/build.sh <name>`.

`./platform/down.sh` deletes the cluster and registry; running bootstrap again recreates them.

## Addresses

| | |
|---|---|
| Portal | http://portal.127.0.0.1.sslip.io |
| Argo CD | http://argocd.127.0.0.1.sslip.io (admin / printed by bootstrap) |
| A service | http://&lt;name&gt;.127.0.0.1.sslip.io |
| Registry | localhost:5050 on your PC, `k3d-microblog-registry:5050` in the cluster |

`*.127.0.0.1.sslip.io` is a public DNS name that points to 127.0.0.1, the same
trick as the team's `81.26.178.49.sslip.io`.

## Troubleshooting

- **Port 80 is taken**: set `HTTP_PORT=8000` in `.env`, run `./platform/down.sh`, then bootstrap again.
- **`*.sslip.io` does not resolve** (some routers block it): add the names to
  `C:\Windows\System32\drivers\etc\hosts` as `127.0.0.1 portal.127.0.0.1.sslip.io`, and the same for argocd.
- **`$'\r': command not found`**: the scripts got Windows line endings. `.gitattributes`
  prevents this for new checkouts; for an existing one run `git add --renormalize . && git checkout -- .`.
- **Service stays Degraded / ImagePullBackOff**: its image is not built yet: `./platform/build.sh <name>`.
- **Preview Builds shows a registry error**: the portal pod cannot reach
  `k3d-microblog-registry:5000`; check `kubectl -n platform logs deploy/portal`.

## Next parts

CI (build on every push), the Microblog services themselves (auth, profile,
media, notification…), PostgreSQL, RabbitMQ and MinIO in the cluster.
