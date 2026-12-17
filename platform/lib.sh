# shellcheck shell=bash
# Shared by the platform scripts. Not meant to be run on its own.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CLUSTER=microblog
REGISTRY=microblog-registry          # k3d calls the container k3d-microblog-registry
REGISTRY_PORT=5050                   # on your PC: localhost:5050
CLUSTER_REGISTRY="k3d-${REGISTRY}:${REGISTRY_PORT}"   # name the cluster pulls images by

info() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mxx\033[0m %s\n' "$*" >&2; exit 1; }

need() {
  for t in "$@"; do
    command -v "$t" >/dev/null || die "$t is not installed (see README: Requirements)"
  done
}

load_env() {
  [[ -f "$ROOT/.env" ]] || die "no .env: copy .env.example to .env and fill it in"
  # strip Windows line endings in case the file was edited in Notepad
  set -a
  # shellcheck disable=SC1090
  source <(tr -d '\r' < "$ROOT/.env")
  set +a
  : "${GITHUB_REPO:?set GITHUB_REPO in .env}"
  : "${GITHUB_TOKEN:?set GITHUB_TOKEN in .env}"
  GITHUB_BRANCH="${GITHUB_BRANCH:-main}"
  DOMAIN="${DOMAIN:-127.0.0.1.sslip.io}"
  HTTP_PORT="${HTTP_PORT:-80}"
  PORT_SUFFIX=""
  [[ "$HTTP_PORT" == 80 ]] || PORT_SUFFIX=":$HTTP_PORT"
  REPO_URL="https://github.com/${GITHUB_REPO}.git"
  export GITHUB_BRANCH DOMAIN HTTP_PORT PORT_SUFFIX REPO_URL
}

# Fill ${VARS} in a manifest from the environment.
render() {
  python3 -c 'import os,sys,string; print(string.Template(open(sys.argv[1]).read()).substitute(os.environ))' "$1"
}
