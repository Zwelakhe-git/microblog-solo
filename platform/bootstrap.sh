#!/usr/bin/env bash
# Sets up the whole platform on your PC: a local Kubernetes cluster (k3d),
# an image registry, Argo CD, and the developer portal. Safe to run again.
# shellcheck source=platform/lib.sh
source "$(dirname "$0")/lib.sh"
need docker k3d kubectl curl git python3
load_env

grep -q "repoURL: ${REPO_URL}" "$ROOT/deploy/apps/portal.yaml" ||
  die "deploy/apps/portal.yaml has another repoURL than ${REPO_URL}. Fix it, commit and push, then run again."
grep -q "${REPO_URL}" "$ROOT/deploy/apps/jenkins.yaml" ||
  die "deploy/apps/jenkins.yaml clones another repository than ${REPO_URL}. Fix url(...) there, commit and push, then run again."
git -C "$ROOT" fetch -q origin "$GITHUB_BRANCH" 2>/dev/null &&
  [[ -z "$(git -C "$ROOT" diff --name-only "origin/$GITHUB_BRANCH" -- deploy charts)" ]] ||
  warn "deploy/ or charts/ differ from GitHub. Argo CD deploys what is on GitHub, so push first."

info "1/7 image registry"
if ! k3d registry get "k3d-${REGISTRY}" >/dev/null 2>&1; then
  k3d registry create "$REGISTRY" --port "$REGISTRY_PORT"
fi

info "2/7 Kubernetes cluster"
if ! k3d cluster get "$CLUSTER" >/dev/null 2>&1; then
  k3d cluster create "$CLUSTER" \
    --registry-use "$CLUSTER_REGISTRY" \
    -p "${HTTP_PORT}:80@loadbalancer" \
    --wait
fi
kubectl config use-context "k3d-${CLUSTER}" >/dev/null

# Cluster DNS: ask public resolvers directly, not whatever DNS WSL/VPN had at startup.
kubectl -n kube-system get configmap coredns -o yaml \
  | sed 's#forward . /etc/resolv.conf#forward . 1.1.1.1 8.8.8.8#' \
  | kubectl apply -f - >/dev/null
kubectl -n kube-system rollout restart deployment coredns >/dev/null
kubectl -n kube-system rollout status deployment coredns --timeout=120s >/dev/null

info "3/7 Argo CD"
kubectl create namespace argocd --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl apply -n argocd --server-side --force-conflicts \
  -f https://raw.githubusercontent.com/argoproj/argo-cd/stable/manifests/install.yaml >/dev/null
kubectl apply --server-side --force-conflicts -f "$ROOT/platform/argocd/config.yaml" >/dev/null
render "$ROOT/platform/argocd/ingress.yaml" | kubectl apply -f - >/dev/null
kubectl -n argocd rollout restart deployment argocd-server >/dev/null   # pick up server.insecure
kubectl -n argocd rollout status deployment argocd-server --timeout=300s >/dev/null
kubectl -n argocd rollout status statefulset argocd-application-controller --timeout=300s >/dev/null

ARGO="http://argocd.${DOMAIN}${PORT_SUFFIX}"
code=000
for i in $(seq 60); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "$ARGO/api/version" || true)
  [[ $code == 200 ]] && break
  [[ $i == 60 ]] && die "Argo CD does not answer at $ARGO (last HTTP status: $code; 000 = nothing listening, 404 = ingress not ready, 3xx = something else owns the port)"
  sleep 3
done

info "4/7 Argo CD token for the portal"
json_field() { python3 -c 'import sys,json; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }
# argo_api METHOD PATH [curl args...]: prints the body, or stops with Argo CD's own error.
argo_api() {
  local method=$1 path=$2 out code; shift 2
  out=$(curl -s -X "$method" -w $'\n%{http_code}' -H 'Content-Type: application/json' "$@" "$ARGO$path") ||
    die "cannot reach $ARGO$path"
  code=${out##*$'\n'}
  [[ $code == 2* ]] || die "Argo CD: $method $path -> HTTP $code: ${out%$'\n'*}"
  printf '%s' "${out%$'\n'*}"
}
ADMIN_PASSWORD=$(kubectl -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d)
[[ -n "$ADMIN_PASSWORD" ]] || die "argocd-initial-admin-secret is missing (was the admin password changed or the secret deleted?)"
old_token=$(kubectl -n platform get secret portal-secrets -o jsonpath='{.data.ARGOCD_TOKEN}' 2>/dev/null | base64 -d || true)
if [[ -n "$old_token" ]] && curl -sf -H "Authorization: Bearer $old_token" "$ARGO/api/v1/applications" >/dev/null; then
  ARGOCD_TOKEN="$old_token"
else
  body=$(argo_api POST /api/v1/session -d "{\"username\":\"admin\",\"password\":\"${ADMIN_PASSWORD}\"}")
  admin_token=$(printf '%s' "$body" | json_field token)
  # The "portal" account comes from argocd-cm; the server can need a moment to see it.
  for i in $(seq 10); do
    if body=$(argo_api POST /api/v1/account/portal/token -H "Authorization: Bearer $admin_token" -d '{"name":"portal"}' 2>/tmp/argo_err); then
      ARGOCD_TOKEN=$(printf '%s' "$body" | json_field token)
      break
    fi
    [[ $i == 10 ]] && die "$(cat /tmp/argo_err)"
    sleep 3
  done
fi

info "5/7 secrets (repository access for Argo CD, settings for the portal)"
# Argo CD reads the (possibly private) repo with your token.
kubectl -n argocd create secret generic repo-microblog-solo \
  --from-literal=type=git --from-literal=url="$REPO_URL" \
  --from-literal=username=git --from-literal=password="$GITHUB_TOKEN" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl -n argocd label secret repo-microblog-solo argocd.argoproj.io/secret-type=repository --overwrite >/dev/null

kubectl create namespace platform --dry-run=client -o yaml | kubectl apply -f - >/dev/null
SESSION_SECRET=$(kubectl -n platform get secret portal-secrets -o jsonpath='{.data.SESSION_SECRET}' 2>/dev/null | base64 -d || true)
[[ -n "$SESSION_SECRET" ]] || SESSION_SECRET=$(head -c 32 /dev/urandom | base64 | tr -d '=+/')
kubectl -n platform create secret generic portal-secrets \
  --from-literal=GITHUB_REPO="$GITHUB_REPO" \
  --from-literal=GITHUB_BRANCH="$GITHUB_BRANCH" \
  --from-literal=GITHUB_TOKEN="$GITHUB_TOKEN" \
  --from-literal=GITHUB_OAUTH_CLIENT_ID="${GITHUB_OAUTH_CLIENT_ID:-}" \
  --from-literal=GITHUB_OAUTH_CLIENT_SECRET="${GITHUB_OAUTH_CLIENT_SECRET:-}" \
  --from-literal=ALLOWED_USERS="${ALLOWED_USERS:-}" \
  --from-literal=SESSION_SECRET="$SESSION_SECRET" \
  --from-literal=ARGOCD_TOKEN="$ARGOCD_TOKEN" \
  --from-literal=PUBLIC_URL="http://portal.${DOMAIN}${PORT_SUFFIX}" \
  --from-literal=ARGOCD_PUBLIC_URL="$ARGO" \
  --from-literal=DOMAIN="$DOMAIN" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null

# Jenkins: admin login, and the GitHub token for cloning and bot commits.
kubectl create namespace ci --dry-run=client -o yaml | kubectl apply -f - >/dev/null
JENKINS_PASSWORD=$(kubectl -n ci get secret jenkins-admin -o jsonpath='{.data.jenkins-admin-password}' 2>/dev/null | base64 -d || true)
[[ -n "$JENKINS_PASSWORD" ]] || JENKINS_PASSWORD=$(head -c 18 /dev/urandom | base64 | tr -d '=+/')
kubectl -n ci create secret generic jenkins-admin \
  --from-literal=jenkins-admin-user=admin --from-literal=jenkins-admin-password="$JENKINS_PASSWORD" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl -n ci create secret generic jenkins-github \
  --from-literal=username="${GITHUB_REPO%%/*}" --from-literal=token="$GITHUB_TOKEN" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null

info "6/7 portal image"
bash "$ROOT/platform/build.sh" portal

info "7/7 root application (Argo CD takes over from here)"
render "$ROOT/platform/argocd/root.yaml" | kubectl apply -f - >/dev/null
kubectl -n platform rollout restart deployment portal >/dev/null 2>&1 || true   # new secret values on re-runs

cat <<DONE

Done. Argo CD needs a minute or two to deploy the portal.

  Portal   http://portal.${DOMAIN}${PORT_SUFFIX}
  Argo CD  ${ARGO}   (user: admin, password: ${ADMIN_PASSWORD})
  Jenkins  http://jenkins.${DOMAIN}${PORT_SUFFIX}   (user: admin, password: ${JENKINS_PASSWORD})
           first start takes a few minutes (it installs plugins)

  kubectl get applications -n argocd     # what Argo CD manages
  kubectl get pods -A                    # everything running
DONE
