#!/usr/bin/env bash
# Checks the Caddyfile with the Caddy image built from deploy/caddy/Dockerfile:
# the Cloudflare module is in it, the real file validates, and (with the
# wildcard certificate swapped for Caddy's own local CA, which needs no DNS)
# a request that fails is logged without its query string, tracking token or
# Referer, and the bare domain refuses the client session routes.
#
#   deploy/caddy/test/run.sh                           builds the image, then tests it
#   CADDY_IMAGE=ghcr.io/... deploy/caddy/test/run.sh   tests an image already built
#
# Needs only docker. The one published port is on 127.0.0.1 (CADDY_TEST_PORT,
# default 18443).
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
caddy_dir="$(cd "$here/.." && pwd)"
port="${CADDY_TEST_PORT:-18443}"
run="enc-caddytest-$$"
image="${CADDY_IMAGE:-}"
failures=0
work="$(mktemp -d)"

cleanup() {
  docker rm -f "$run" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

if [ -z "$image" ]; then
  image="encomendo-caddy-deploytest:$$"
  docker build -q -t "$image" -f "$caddy_dir/Dockerfile" "$caddy_dir" >/dev/null
fi

# Cloudflare tokens are 40 characters of [A-Za-z0-9_-]; the module checks.
env_args=(-e ADMIN_HOST=admin.localhost -e API_HOST=api.localhost -e BASE_DOMAIN=localhost
  -e CLOUDFLARE_API_TOKEN=abcdefghijklmnopqrstuvwxyzABCDEFGHIJ_-12)

ok() { printf 'ok    %s\n' "$1"; }
fail() { printf 'FAIL  %s\n' "$1"; failures=$((failures + 1)); }
has() { if grep -qF -- "$3" <<<"$2"; then ok "$1"; else fail "$1 (missing: $3)"; fi; }
lacks() { if grep -qF -- "$3" <<<"$2"; then fail "$1 (found: $3)"; else ok "$1"; fi; }

has "image has the Cloudflare DNS module" "$(docker run --rm "$image" caddy list-modules)" "dns.providers.cloudflare"

if docker run --rm -v "$caddy_dir:/etc/caddy:ro" "${env_args[@]}" "$image" caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1; then
  ok "caddy validate on the real Caddyfile"
else
  fail "caddy validate on the real Caddyfile"
fi
if docker run --rm -v "$caddy_dir:/etc/caddy:ro" "$image" caddy fmt /etc/caddy/Caddyfile | diff -q - "$caddy_dir/Caddyfile" >/dev/null; then
  ok "Caddyfile is formatted (caddy fmt)"
else
  fail "Caddyfile is formatted (caddy fmt)"
fi

# The real file, but with the DNS-01 certificate replaced by the local CA:
# "localhost" names cannot get a public certificate, so nothing else changes.
sed '/^\ttls {/,/^\t}/c\\ttls internal' "$caddy_dir/Caddyfile" >"$work/Caddyfile"
has "the test copy swapped only the tls block" "$(cat "$work/Caddyfile")" "tls internal"

# The upstream "web" does not exist: every proxied request fails with a 502,
# and Caddy logs the failed request.
docker run -d --name "$run" -p "127.0.0.1:$port:443" -v "$work:/etc/caddy:ro" "${env_args[@]}" "$image" >/dev/null
for _ in $(seq 1 50); do
  curl -sk -o /dev/null --resolve "loja.localhost:$port:127.0.0.1" "https://loja.localhost:$port/" && break
  sleep 0.2
done

call() { curl -sk -o /dev/null -w '%{http_code}' --path-as-is --resolve "$1:$port:127.0.0.1" -H 'Referer: https://loja.localhost/p/SECRETREF' "https://$1:$port$2"; }
call loja.localhost '/p/SECRETTOK?x=SECRETQ' >/dev/null
call loja.localhost '/api/v1/store/track/SECRETTOK/claim?q=maria' >/dev/null
call loja.localhost '//p/SECRETTOK' >/dev/null
call loja.localhost '/P/SECRETTOK' >/dev/null
call loja.localhost '/a?q=maria' >/dev/null
sleep 1
all="$(docker logs "$run" 2>&1)"
log="$(grep '"http.log.error"' <<<"$all" || true)"
has "a failed request is logged" "$log" '"status":502'
# Everything Caddy writes, not only the error entries of the HTTP app.
for secret in SECRETTOK SECRETQ SECRETREF maria; do
  lacks "Caddy's output never holds $secret" "$all" "$secret"
done
has "log masks the /p/ token" "$log" '"uri":"/p/[token]"'
has "log masks the API tracking token" "$log" '"uri":"/api/v1/store/track/[token]"'
has "log hides a path that is not canonical" "$log" '"uri":"/[non-canonical]"'
has "log keeps a plain path, without its query" "$log" '"uri":"/a"'

has "store host goes to the web upstream" "$(call loja.localhost /)" "502"
for path in /auth/client /auth/client/refresh /AUTH/Client/refresh; do
  for host in localhost admin.localhost api.localhost; do
    has "$host refuses $path" "$(call "$host" "$path")" "404"
  done
done
has "a store host does not" "$(call loja.localhost /auth/client/refresh)" "502"
has "conta does not" "$(call conta.localhost /auth/client)" "502"
has "admin still serves its app" "$(call admin.localhost /)" "502"
has "conta goes to the web upstream" "$(call conta.localhost /entrar)" "502"

if [ "$failures" -ne 0 ]; then
  printf '\n%s check(s) failed\n' "$failures"
  exit 1
fi
printf '\nall checks passed\n'
