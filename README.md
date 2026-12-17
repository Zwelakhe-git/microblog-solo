# microblog-solo

A one-person copy of the team Microblog project, platform included. Part one
is the **developer portal**: an Internal Developer Platform that creates
microservices through a "Golden Path" and deploys them with GitOps.

```
 you ──► portal ──commit──► GitHub ◄──polls── Jenkins ──kaniko──► registry
                              ▲                  │
                              └── bot commits ───┘  (new image tag in deploy/values)
                              │
                           watches
                              │
                           Argo CD ──deploys──► k3d cluster ──status──► portal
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
| `platform/data/` | PostgreSQL, Redis, RabbitMQ, MinIO (Argo CD app `data`, namespace `data`) |
| `db/` | the team's migrations + runner, applied before every sync of Argo CD app `db` |
| `Jenkinsfile` | the CI pipeline (Jenkins itself: `deploy/apps/jenkins.yaml`) |

## How the pieces fit

1. **Create Service** in the portal renders `portal/internal/golden/template/`
   and commits it through the GitHub API: Go code, a values file, an Argo CD Application.
2. Argo CD's **root** application watches `deploy/apps/`. It sees the new file
   and creates the service's Application, which renders `charts/service` with
   the service's values file and applies it to the cluster.
3. **Jenkins** polls GitHub every minute. For each service changed since its
   last successful build, kaniko builds the image and pushes it to the local
   registry with a tag like `20261217-1604-abc1234` (and `latest`).
4. Jenkins' bot commits that tag into `deploy/values/<name>.yaml`
   (`[skip ci]`, so it does not trigger itself). Argo CD deploys it. The portal
   records the first Healthy ("time to first deploy") and every deploy.
5. **Preview Builds** pins a service to any tag in the registry (a Helm
   parameter on its Application); later CI deploys do not override a pin.
6. **Delete** removes the service's files in one commit. Argo CD prunes the
   Application, and its finalizer deletes the Deployment, Service and Ingress.

`./platform/build.sh <name>` still builds by hand when Jenkins is not around.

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
4. Open http://portal.localhost and create a service.
5. `git pull`, then `./platform/build.sh <name>`.

`./platform/down.sh` deletes the cluster and registry; running bootstrap again recreates them.

## Addresses

With `HTTP_PORT=8000` in `.env`, add `:8000` to each.

| | |
|---|---|
| Portal | http://portal.localhost |
| Argo CD | http://argocd.localhost (admin / printed by bootstrap) |
| Jenkins | http://jenkins.localhost (admin / printed by bootstrap) |
| A service | http://&lt;name&gt;.localhost |
| RabbitMQ UI | http://rabbitmq.localhost (microblog / printed by bootstrap) |
| MinIO console | http://minio.localhost (microblog / printed by bootstrap) |
| PostgreSQL | `kubectl -n data exec -it postgres-0 -- psql -U microblog microblog` |
| Registry | localhost:5050 on your PC, `k3d-microblog-registry:5050` in the cluster |

Names ending in `.localhost` always mean 127.0.0.1: Chrome, curl and Linux
answer them without asking DNS. One port then serves every app: Traefik (the
cluster's ingress) reads the name the browser sends and picks the app. The team
server does the same with `*.81.26.178.49.sslip.io`, a public DNS name that
points to that IP.

## Settings for services

Every service gets the Secret `microblog-env` (namespace `microblog`) as
environment variables, with the same names as in the team project:
`POSTGRES_*`, `REDIS_*`, `RABBITMQ_*` (exchange `microblog.events`), `MINIO_*`
(bucket `microblog-media`), and `<NAME>_SERVICE_URL` for every service
(`http://<name>.microblog.svc.cluster.local`). Inside the cluster every
service listens on 8080 (`PORT` and `APP_PORT`); its Service answers on port 80.
`platform/bootstrap.sh` creates the passwords once and reuses them.

New migrations: add `db/migrations/NNNN_name.sql` and list it in
`db/kustomization.yaml`. Never edit an applied migration (the runner checks
checksums); write a new one instead.

## Troubleshooting

- **Port 80 is taken**: set `HTTP_PORT=8000` in `.env`, run `./platform/down.sh`, then bootstrap again.
- **Argo CD shows "Unknown" / `failed to list refs ... EOF`**: pods cannot reach
  GitHub. A VPN in TUN mode can break traffic from pods (but not from WSL or
  Docker). Turn it off, or route `github.com` and `githubusercontent.com` directly.
- **`$'\r': command not found`**: the scripts got Windows line endings. `.gitattributes`
  prevents this for new checkouts; for an existing one run `git add --renormalize . && git checkout -- .`.
- **Service stays Degraded / ImagePullBackOff**: its image is not built yet. Check the build in Jenkins, or run `./platform/build.sh <name>`.
- **Preview Builds shows a registry error**: the portal pod cannot reach
  `k3d-microblog-registry:5000`; check `kubectl -n platform logs deploy/portal`.

## Next parts

The Microblog services themselves (auth, profile,
media, notification…), PostgreSQL, RabbitMQ and MinIO in the cluster.
