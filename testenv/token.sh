#!/usr/bin/env bash
# Copyright Timo Furrer 2026
# SPDX-License-Identifier: MPL-2.0

# Waits for the test instance and prints the environment for the acceptance
# tests: eval "$(testenv/token.sh)"
set -euo pipefail

url="http://127.0.0.1:${PAPERLESS_TESTENV_PORT:-8000}"
for _ in $(seq 1 120); do
  if token=$(curl -fsS --form-string username=admin --form-string password=admin "$url/api/token/" 2>/dev/null); then
    printf 'export PAPERLESS_URL=%s\n' "$url"
    printf 'export PAPERLESS_TOKEN=%s\n' "$(printf '%s' "$token" | sed -E 's/.*"token":"([^"]+)".*/\1/')"
    exit 0
  fi
  sleep 2
done
echo "Paperless-ngx test instance at $url did not come up" >&2
exit 1
