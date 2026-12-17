#!/usr/bin/env bash
# Build a service's image by hand and push it to the local registry.
# Normally Jenkins does this on every push (see Jenkinsfile); this is the fallback.
#   ./platform/build.sh feed-service      (code in services/feed-service)
#   ./platform/build.sh portal            (code in portal)
# Pushes two tags: a fixed one (YYYYMMDD-HHMM-<commit>) for Preview Builds,
# and "latest", which is what a service runs until you pin a version.
# shellcheck source=platform/lib.sh
source "$(dirname "$0")/lib.sh"
need docker git

name="${1:?usage: build.sh <service-name|portal>}"
if [[ "$name" == portal ]]; then dir="$ROOT/portal"; ns=platform; else dir="$ROOT/services/$name"; ns=microblog; fi
[[ -f "$dir/Dockerfile" ]] || die "no Dockerfile in ${dir#"$ROOT"/} (did you git pull after creating the service?)"

commit=$(git -C "$ROOT" rev-parse --short HEAD)
[[ -z "$(git -C "$ROOT" status --porcelain -- "$dir")" ]] || commit="${commit}-dirty"
tag="$(date +%Y%m%d-%H%M)-${commit}"
image="localhost:${REGISTRY_PORT}/${name}"

info "building ${name}:${tag}"
docker build -t "${image}:${tag}" -t "${image}:latest" "$dir"
docker push -q "${image}:${tag}"
docker push -q "${image}:latest"

# A service running "latest" only gets the new image when its pod restarts.
if command -v kubectl >/dev/null && kubectl -n "$ns" get deployment "$name" >/dev/null 2>&1; then
  running=$(kubectl -n "$ns" get deployment "$name" -o jsonpath='{.spec.template.spec.containers[0].image}')
  if [[ "$running" == *:latest ]]; then
    kubectl -n "$ns" rollout restart deployment "$name" >/dev/null
    info "restarted ${name} to run the new latest"
  else
    info "${name} runs ${running##*:} (set by Jenkins or Preview Builds); pick ${tag} on the portal's Preview Builds page to run this build"
  fi
fi
info "pushed ${name}:${tag} and ${name}:latest"
