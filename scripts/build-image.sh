#!/usr/bin/env bash
# Builds the container image on the Docker host, in a builder with a memory limit,
# so the services running there are not disturbed. Usage: build-image.sh <ssh host> <version> [share]
# The image is for the processor of that host; "local" as host builds on this machine.
# "share" builds doggofon:<version>, the image for other people, without what may not be passed on.
set -euo pipefail
cd "$(dirname "$0")/.."
host=$1 version=$2 name=doggofon-furbo furbo=1
if [ "${3:-}" = share ]; then name=doggofon furbo=0; fi
[[ $version =~ ^[0-9A-Za-z.-]+$ ]] || { echo "bad version" >&2; exit 1; }
# The apps compare themselves with the version in their project.
app=$(sed -n 's/^ *MARKETING_VERSION: "\([0-9.]*\)"$/\1/p' apple/project.yml)
[[ $app =~ ^[0-9]+(\.[0-9]+)*$ ]] || { echo "no app version" >&2; exit 1; }
run() { if [ "$host" = local ]; then bash -c "$1"; else ssh "$host" "$1"; fi; }
COPYFILE_DISABLE=1 tar cz --no-xattrs --exclude node_modules --exclude internal/webui/dist \
  Dockerfile .dockerignore NOTICE LICENSE go.mod go.sum cmd internal scripts web |
  run "docker buildx inspect doggofon-builder >/dev/null 2>&1 || docker buildx create --name doggofon-builder --driver docker-container \
      --driver-opt memory=1500m --driver-opt memory-swap=2500m --driver-opt cpu-quota=200000 >/dev/null
    docker buildx build --builder doggofon-builder --progress plain --build-arg VERSION=$version --build-arg APP_VERSION=$app --build-arg FURBO=$furbo -t $name:$version --load -
    status=\$?
    docker buildx prune --builder doggofon-builder --max-used-space 1gb -f >/dev/null
    docker buildx stop doggofon-builder
    exit \$status"
