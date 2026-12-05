#!/usr/bin/env bash
# Checks the web image's nginx the way production runs it: store hosts get the
# head fragment by SSI, the right Referrer-Policy and Content-Security-Policy,
# and the access log never holds a tracking token or a query string.
#
#   deploy/web/test/run.sh                          builds deploy/web.Dockerfile, then tests it
#   WEB_IMAGE=ghcr.io/... deploy/web/test/run.sh    tests an image already built
#
# Needs only docker. Containers and the network are named per run, and the
# one published port is on 127.0.0.1 (WEB_TEST_PORT, default 18080).
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
port="${WEB_TEST_PORT:-18080}"
run="enc-webtest-$$"
image="${WEB_IMAGE:-}"
stub_image="nginxinc/nginx-unprivileged:1.31-alpine"
failures=0

cleanup() {
  docker rm -f "$run-web" "$run-api" >/dev/null 2>&1 || true
  docker network rm "$run" >/dev/null 2>&1 || true
}
trap cleanup EXIT

if [ -z "$image" ]; then
  image="encomendo-web-deploytest:$$"
  docker build -q -t "$image" -f "$root/deploy/web.Dockerfile" "$root" >/dev/null
fi

env_args=(-e ADMIN_HOST=admin.test.local -e BASE_DOMAIN=test.local -e STORAGE_HOST=r2.test.example)

ok() { printf 'ok    %s\n' "$1"; }
fail() { printf 'FAIL  %s\n' "$1"; failures=$((failures + 1)); }
# has NAME TEXT NEEDLE: TEXT contains NEEDLE literally.
has() { if grep -qF -- "$3" <<<"$2"; then ok "$1"; else fail "$1 (missing: $3)"; fi; }
# lacks NAME TEXT NEEDLE: TEXT does not contain NEEDLE.
lacks() { if grep -qF -- "$3" <<<"$2"; then fail "$1 (found: $3)"; else ok "$1"; fi; }

# get HOST PATH [curl args] prints the body; head_of prints the headers.
get() { local h="$1" p="$2"; shift 2; curl -s --path-as-is -H "Host: $h" "$@" "http://127.0.0.1:$port$p"; }
head_of() { local h="$1" p="$2"; shift 2; curl -s --path-as-is -o /dev/null -D - -H "Host: $h" "$@" "http://127.0.0.1:$port$p" | tr -d '\r'; }
header() { grep -i "^$2:" <<<"$1" || true; }

# 1. The rendered config is valid (the api name resolves to nothing here).
if docker run --rm --add-host api:127.0.0.1 "${env_args[@]}" "$image" nginx -t >/dev/null 2>&1; then
  ok "nginx -t on the rendered template"
else
  fail "nginx -t on the rendered template"
  docker run --rm --add-host api:127.0.0.1 "${env_args[@]}" "$image" nginx -t || true
fi

docker network create "$run" >/dev/null
docker run -d --name "$run-api" --network "$run" --network-alias api \
  -v "$here/stub-api.conf:/etc/nginx/conf.d/default.conf:ro" "$stub_image" >/dev/null
docker run -d --name "$run-web" --network "$run" -p "127.0.0.1:$port:8080" "${env_args[@]}" "$image" >/dev/null
for _ in $(seq 1 50); do
  curl -sf -o /dev/null -H "Host: x.test.local" "http://127.0.0.1:$port/" && break
  sleep 0.2
done

# 2. The head: a store host's pages carry the API's fragment.
page="$(get loja.test.local / -H 'Accept-Encoding: gzip')"
has "store page: SSI include resolved with the store's Host" "$page" "<title>Loja loja.test.local</title>"
has "store page: og tags in the head" "$page" 'og:title'
has "store page: the include asked for an uncompressed fragment" "$page" "ae=[]"
lacks "store page: no include directive left" "$page" "include virtual"
has "store page: fragment directives are not evaluated" "$page" '<!--# echo var="remote_addr" -->'
has "store page: static title stays as the fallback" "$page" "<title>Encomendo</title>"
has "the built index.html kept the include" "$(docker run --rm --entrypoint cat "$image" /usr/share/nginx/store/index.html)" 'include virtual="/api/v1/store/head"'
has "a deep link is served the same page" "$(get loja.test.local /p/abc)" "<title>Loja loja.test.local</title>"
# Anything but a 200 from the head answers an empty fragment: a 503, a
# redirect (nginx's own redirect page has a <title>) and a 410 whose body
# is a <meta http-equiv=refresh> must never reach the page.
for mode in 1 302 410; do
  failed="$(get loja.test.local / -H "X-Stub-Fail: $mode")"
  has "head answers $mode: static head" "$failed" "<title>Encomendo</title>"
  lacks "head answers $mode: nothing of its body pasted in" "$failed" "STUB-ERROR-BODY"
  lacks "head answers $mode: no refresh or redirect markup" "$failed" "http-equiv"
  lacks "head answers $mode: no foreign host in the page" "$failed" "evil.example"
  lacks "head answers $mode: no error page title" "$failed" "Found</title>"
  lacks "head answers $mode: no SSI error text" "$failed" "an error occurred"
done
has "API paths are proxied, and SSI never runs on them" "$(get loja.test.local /api/v1/other)" '<!--# echo var="remote_addr" -->'
lacks "admin host: no SSI" "$(get admin.test.local /)" "Loja"

# 3. Referrer-Policy.
for path in /p/abc /P/abc '/entrar?volta=https://x.test.local' /entrar /pedido-feito '/pedido-feito?x=1'; do
  has "Referrer-Policy no-referrer on $path" "$(header "$(head_of loja.test.local "$path")" referrer-policy)" "no-referrer"
done
for path in / /kits/1 /minhas-encomendas /index.html; do
  has "Referrer-Policy same-origin on $path" "$(header "$(head_of loja.test.local "$path")" referrer-policy)" "same-origin"
done
# Google Identity Services needs the origin on conta's sign-in page, and
# only there.
for path in /entrar '/entrar?volta=https://loja.test.local'; do
  has "Referrer-Policy strict-origin on conta $path" "$(header "$(head_of conta.test.local "$path")" referrer-policy)" "strict-origin"
done
for path in /p/abc /pedido-feito; do
  has "Referrer-Policy no-referrer on conta $path" "$(header "$(head_of conta.test.local "$path")" referrer-policy)" "no-referrer"
done
has "Referrer-Policy same-origin on conta /minhas-encomendas" "$(header "$(head_of conta.test.local /minhas-encomendas)" referrer-policy)" "same-origin"
lacks "a store host's /entrar never gets strict-origin" "$(header "$(head_of loja.test.local /entrar)" referrer-policy)" "strict-origin"

# 4. Content-Security-Policy.
store_csp="$(header "$(head_of loja.test.local /p/abc)" content-security-policy)"
has "store CSP: img-src" "$store_csp" "img-src 'self' data: https://*.test.local r2.test.example;"
has "store CSP: script-src self only" "$store_csp" "script-src 'self';"
has "store CSP: connect-src self only" "$store_csp" "connect-src 'self';"
has "store CSP: no framing, no base, own forms" "$store_csp" "frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
lacks "store CSP: nothing of Google" "$store_csp" "google"
for path in / /index.html /entrar; do
  has "store CSP on $path" "$(header "$(head_of loja.test.local "$path")" content-security-policy)" "default-src 'self'"
done
asset="$(get loja.test.local / | grep -o '/assets/[^"]*\.js' | head -1)"
has "store CSP on an asset" "$(header "$(head_of loja.test.local "$asset")" content-security-policy)" "default-src 'self'"
conta_csp="$(header "$(head_of conta.test.local /entrar)" content-security-policy)"
has "conta CSP: Google script" "$conta_csp" "script-src 'self' https://accounts.google.com/gsi/client;"
has "conta CSP: Google frame" "$conta_csp" "frame-src https://accounts.google.com/gsi/;"
has "conta CSP: Google calls" "$conta_csp" "connect-src 'self' https://accounts.google.com/gsi/;"
has "conta CSP: Google style" "$conta_csp" "style-src 'self' https://accounts.google.com/gsi/style;"
has "conta CSP: still no framing" "$conta_csp" "frame-ancestors 'none'"
lacks "API answers carry no page CSP" "$(head_of loja.test.local /api/v1/other)" "Content-Security-Policy"
admin_csp="$(header "$(head_of admin.test.local /)" content-security-policy)"
has "admin CSP is its own" "$admin_csp" "frame-src 'self' https://www.facebook.com https://web.facebook.com https://staticxx.facebook.com; frame-ancestors 'none'"
lacks "store CSP never frames Facebook" "$(header "$(head_of loja.test.local /)" content-security-policy)" "facebook.com"

# 5. The access log: no token, no query string, no Referer.
get loja.test.local '/p/SECRETTOK?x=SECRETQ' -H 'Referer: https://loja.test.local/p/SECRETREF' >/dev/null
get loja.test.local '/api/v1/store/track/SECRETTOK/claim?q=maria' -H 'Referer: https://loja.test.local/p/SECRETREF' >/dev/null
get loja.test.local '/track/SECRETTOK' >/dev/null
get loja.test.local '/P/SECRETTOK' >/dev/null
get loja.test.local '//p/SECRETTOK' >/dev/null
get loja.test.local '/./p/SECRETTOK' >/dev/null
get loja.test.local '/x/../p/SECRETTOK' >/dev/null
get loja.test.local '/%70/SECRETTOK' >/dev/null
get loja.test.local '/p%2FSECRETTOK' >/dev/null
get loja.test.local '/?q=maria&x=SECRETQ' >/dev/null
get loja.test.local '/entrar?volta=SECRETQ' >/dev/null
get admin.test.local '/api/v1/admin/orders?q=maria' >/dev/null
sleep 1
log="$(docker logs "$run-web" 2>&1)"
for secret in SECRETTOK SECRETQ SECRETREF maria; do
  lacks "log never holds $secret" "$log" "$secret"
done
has "log masks /p/ token" "$log" '"GET /p/[token]"'
has "log masks /track/ token" "$log" '"GET /track/[token]"'
has "log masks the API tracking token" "$log" '"GET /api/v1/store/track/[token]"'
has "log hides a path that is not canonical" "$log" '"GET /[non-canonical]"'
has "log keeps a plain path, without its query" "$log" '"GET /"'
has "log keeps the admin path, without its query" "$log" '"GET /api/v1/admin/orders"'

# 6. The error log: a failing upstream must not write the request line
# (query string, customer names) on any host, admin included. The stub
# closes these two paths without an answer, so nginx logs an upstream error.
get admin.test.local '/api/v1/admin/orders?q=SECRETQ2' >/dev/null
get loja.test.local '/api/v1/store/track/SECRETTOK2?x=SECRETQ2' >/dev/null
sleep 1
log="$(docker logs "$run-web" 2>&1)"
has "the failed admin request is in the access log" "$log" '"GET /api/v1/admin/orders" 502'
lacks "error log never holds SECRETQ2" "$log" "SECRETQ2"
lacks "error log never holds SECRETTOK2" "$log" "SECRETTOK2"
lacks "error log holds no upstream error line" "$log" "[error]"

if [ "$failures" -ne 0 ]; then
  printf '\n%s check(s) failed\n' "$failures"
  exit 1
fi
printf '\nall checks passed\n'
