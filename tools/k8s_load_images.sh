#!/usr/bin/env bash
# Copy locally built/cached images into Docker Desktop's Kubernetes node.
# Docker Desktop's "kind" cluster has its own containerd image store and cannot
# see images built with `docker build`, so we stream them in with `ctr import`.
set -euo pipefail

NODE="${K8S_NODE_CONTAINER:-desktop-control-plane}"
IMAGES=(
  dpe-backend:local
  dpe-frontend:local
  dpe-cpp-inference:local
  confluentinc/cp-zookeeper:7.5.0
  confluentinc/cp-kafka:7.5.0
  redis:7.2-alpine
  gvenzl/oracle-free:23.26.1-slim
)
if [[ $# -gt 0 ]]; then IMAGES=("$@"); fi

for image in "${IMAGES[@]}"; do
  echo "loading ${image} into ${NODE}"
  docker save --platform "linux/$(docker info --format '{{.Architecture}}' | sed 's/aarch64/arm64/;s/x86_64/amd64/')" "${image}" \
    | docker exec -i "${NODE}" ctr -n k8s.io images import --local - >/dev/null
done
docker exec "${NODE}" crictl images | grep -E 'dpe-|cp-kafka|cp-zookeeper|redis|oracle-free'
