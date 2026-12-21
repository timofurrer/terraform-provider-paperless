#!/usr/bin/env bash
# Copyright Timo Furrer 2026
# SPDX-License-Identifier: MPL-2.0

# Runs the disposable test instance from compose.yaml as a Podman pod, for
# machines where podman-compose cannot create bridge networks. Several pods
# can run side by side on different ports.
#
#   testenv/pod.sh up   [name] [port]   # default: plptest 8000
#   testenv/pod.sh down [name]
#   eval "$(PAPERLESS_TESTENV_PORT=<port> testenv/token.sh)"
set -euo pipefail

cmd=${1:-}
name=${2:-plptest}
port=${3:-8000}
dir=$(cd "$(dirname "$0")" && pwd)

image() { grep -Eo "image: *[^ ]*$1[^ ]*" "$dir/compose.yaml" | sed -E 's/image: *//'; }

case "$cmd" in
up)
  podman pod create --name "$name" -p "127.0.0.1:$port:8000" >/dev/null
  podman run -d --pod "$name" --name "$name-valkey" "$(image valkey)" \
    valkey-server --save "" --appendonly no >/dev/null
  podman run -d --pod "$name" --name "$name-paperless" \
    -e PAPERLESS_REDIS=redis://localhost:6379 \
    -e PAPERLESS_SECRET_KEY=testenv-only-not-a-secret \
    -e PAPERLESS_ADMIN_USER=admin \
    -e PAPERLESS_ADMIN_PASSWORD=admin \
    -e PAPERLESS_ADMIN_MAIL=admin@example.com \
    -e PAPERLESS_TIME_ZONE=UTC \
    -e PAPERLESS_EMAIL_TASK_CRON=disable \
    -e PAPERLESS_TRAIN_TASK_CRON=disable \
    -e PAPERLESS_INDEX_TASK_CRON=disable \
    -e PAPERLESS_SANITY_TASK_CRON=disable \
    "$(image paperless-ngx)" >/dev/null
  echo "pod $name starting on 127.0.0.1:$port; then: eval \"\$(PAPERLESS_TESTENV_PORT=$port testenv/token.sh)\""
  ;;
down)
  podman pod rm -f "$name" >/dev/null
  ;;
*)
  echo "usage: $0 up|down [name] [port]" >&2
  exit 2
  ;;
esac
