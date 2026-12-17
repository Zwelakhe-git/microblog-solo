#!/usr/bin/env bash
# Delete the cluster and the registry (all images). Your code and GitHub are untouched.
# shellcheck source=platform/lib.sh
source "$(dirname "$0")/lib.sh"
need k3d
k3d cluster delete "$CLUSTER" || true
k3d registry delete "k3d-${REGISTRY}" || true
