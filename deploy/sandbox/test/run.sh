#!/usr/bin/env bash
# Checks that every local stack lets its own admin upload photos: the admin
# sends a photo straight to the bucket with a signed PUT (ADR 0028), so the
# browser refuses it unless the admin's origin (the API's ADMIN_ORIGIN) is in
# the Silo service's MINIO_API_CORS_ALLOW_ORIGIN. The sandbox overlay serves
# the admin at https://admin.localtest.me, and missing it there broke every
# upload on `make dev-up-sandbox`.
#
#   deploy/sandbox/test/run.sh
#
# Needs only docker compose: it renders the compose files, it starts nothing.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
deploy="$(cd "$here/../.." && pwd)"
failures=0

ok() { printf 'ok    %s\n' "$1"; }
fail() { printf 'FAIL  %s\n' "$1"; failures=$((failures + 1)); }

# The sandbox overlay requires its credentials; any value renders.
export MELHOR_ENVIO_SANDBOX_CLIENT_ID=test MELHOR_ENVIO_SANDBOX_CLIENT_SECRET=test

# env_of SERVICE NAME FILES...: the rendered value of one environment entry.
env_of() {
  local service="$1" name="$2"
  shift 2
  docker compose --env-file /dev/null "$@" config --format json |
    python3 -I -c 'import json,sys; s=json.load(sys.stdin)["services"][sys.argv[1]]; print((s.get("environment") or {}).get(sys.argv[2], ""))' "$service" "$name"
}

# check LABEL FILES...: the api's admin origin is one of minio's CORS origins.
check() {
  local label="$1"
  shift
  local files=()
  for f in "$@"; do files+=(-f "$deploy/$f"); done
  local origin cors
  origin="$(env_of api ADMIN_ORIGIN "${files[@]}")"
  cors="$(env_of minio MINIO_API_CORS_ALLOW_ORIGIN "${files[@]}")"
  if [[ ",$cors," == *",$origin,"* ]]; then
    ok "$label: $origin may upload photos"
  else
    fail "$label: admin origin $origin is not in minio's CORS origins ($cors)"
  fi
}

check "stack" docker-compose.yml
check "dev" docker-compose.yml docker-compose.dev.yml
check "sandbox" docker-compose.yml docker-compose.dev.yml docker-compose.sandbox.yml

if [ "$failures" -gt 0 ]; then
  printf '%d check(s) failed\n' "$failures"
  exit 1
fi
