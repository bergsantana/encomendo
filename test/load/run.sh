#!/usr/bin/env bash
# Runs the k6 load test of test/load against a LOCAL stack (make stack-up).
#
#   scripts/worktree-env.sh <slot>      # optional: own project name and ports
#   make stack-up
#   test/load/run.sh
#
# What it does, in order: seeds the database (seed.sql, as the postgres
# superuser, through the stack's own postgres container), clears the rate-limit
# counts in the stack's Redis, then runs store-reads.js and compras.js with
# grafana/k6 on the compose network while docker stats is sampled, and prints
# the summaries and what Postgres and Redis saw. Files land in
# test/load/results/.
#
# It refuses any target that is not the compose network's `web` service,
# localhost or *.localhost, and any compose project whose postgres was not
# started from deploy/docker-compose.yml with the stock postgres image, or
# whose api runs as production: the seed has a known password and the run
# floods the API, so neither may ever reach a shared or production host. The
# production host's project is named `encomendo` too, so the project's name
# is no protection.
#
# Environment:
#   TARGET      base URL, default http://web:8080 (the web container, on the compose network)
#   DURATION_STORE, DURATION_COMPRAS   shorten the runs, such as 30s (default 5m and 3m)
#   TO_RECEIVE_RATE   requests per second of "Receber itens" in compras.js, default 3; 0 measures "A comprar" alone
#   ONLY        store-reads or compras, to run one script
#   SKIP_SEED=1 keep the data of an earlier run
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

# k6 v2.4.0, pinned by digest (ADR 0034).
K6_IMAGE="grafana/k6@sha256:3d8e5c7f1d53ec59408c2ffbd9943602a0985ffcbd4a2430ec00f3ffca89796e"

target="${TARGET:-http://web:8080}"
case "$target" in
  http://*) ;;
  *) echo "run.sh: TARGET must start with http:// (got '$target')" >&2; exit 1 ;;
esac
host="${target#http://}"
host="${host%%[:/]*}"
case "$host" in
  web) network_mode=compose ;;
  localhost | 127.0.0.1 | *.localhost) network_mode=host ;;
  *)
    echo "run.sh: refusing target host '$host': only the compose network's web service, localhost and *.localhost" >&2
    exit 1
    ;;
esac

[ -f .env ] || { echo "run.sh: no .env; run make stack-up first" >&2; exit 1; }
project="$(sed -n 's/^COMPOSE_PROJECT_NAME=//p' .env | tail -1)"
project="${COMPOSE_PROJECT_NAME:-${project:-encomendo}}"
compose=(docker compose --env-file .env -f deploy/docker-compose.yml)
export COMPOSE_PROJECT_NAME="$project"

for svc in postgres redis api web; do
  [ -n "$("${compose[@]}" ps --status running -q "$svc")" ] || { echo "run.sh: $svc is not running; run make stack-up" >&2; exit 1; }
done

# The target check above looks only at TARGET. This one looks at what the
# compose project actually is: the production host's project is named
# `encomendo` too, and `compose exec postgres` would reach its database. So
# before anything touches a container, the postgres container must come from
# the local base file, not from the production one, with the stock postgres
# image (production's is {IMAGE_REPO}/postgres, which archives WAL), and the
# api must not run as production.
inspect() { docker inspect -f "$1" "$2"; }
refuse() { echo "run.sh: refusing to run: $1" >&2; exit 1; }
pg="$("${compose[@]}" ps --status running -q postgres)"
api="$("${compose[@]}" ps --status running -q api)"
files="$(inspect '{{index .Config.Labels "com.docker.compose.project.config_files"}}' "$pg")"
case ",$files," in
  *docker-compose.prod*) refuse "the postgres container was started from $files, a production file" ;;
esac
case ",$files" in
  *"/deploy/docker-compose.yml,"* | *"/deploy/docker-compose.yml") ;;
  *) refuse "the postgres container was not started from deploy/docker-compose.yml (compose files: '$files')" ;;
esac
case "$(inspect '{{.Config.Image}}' "$pg")" in
  */postgres:*) refuse "the postgres image is the production one (an IMAGE_REPO image)" ;;
esac
if inspect '{{range .Config.Env}}{{println .}}{{end}}' "$api" | grep -qx 'APP_ENV=production'; then
  refuse "the api container runs with APP_ENV=production"
fi

if [ "$network_mode" = compose ]; then
  network_args=(--network "${project}_default")
else
  network_args=(--network host)
fi

out="$root/test/load/results"
mkdir -p "$out"
rm -f "$out"/*.json "$out"/*.txt

if [ "${SKIP_SEED:-0}" != 1 ]; then
  echo "== seed"
  "${compose[@]}" exec -T -e PGOPTIONS="-c encomendo.local_throwaway=on" postgres \
    psql -q -U postgres -d encomendo -v ON_ERROR_STOP=1 -f - < test/load/seed.sql >/dev/null
fi

redis() { "${compose[@]}" exec -T redis redis-cli "$@"; }
psql_q() { "${compose[@]}" exec -T postgres psql -U postgres -d encomendo -At -c "$1"; }

# The per-IP limits of an earlier run must not count against this one.
redis eval "for _, k in ipairs(redis.call('keys', 'g:rl:*')) do redis.call('del', k) end" 0 >/dev/null
redis config resetstat >/dev/null
psql_q "select pg_stat_reset()" >/dev/null

(
  while true; do
    date +%T
    docker stats --no-stream --format 'table {{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}' \
      $("${compose[@]}" ps -q postgres redis api web)
    sleep 20
  done
) >"$out/stats.txt" 2>&1 &
sampler=$!
trap 'kill "$sampler" 2>/dev/null || true' EXIT

status=0
run_k6() { # run_k6 script duration-variable
  echo "== $1"
  docker run --rm "${network_args[@]}" --user "$(id -u):$(id -g)" \
    -v "$root/test/load:/load:ro" -v "$out:/out" \
    -e "TARGET=$target" ${TO_RECEIVE_RATE:+-e "TO_RECEIVE_RATE=$TO_RECEIVE_RATE"} ${2:+-e "DURATION=$2"} \
    "$K6_IMAGE" run --summary-export "/out/$1.json" "/load/$1.js" 2>&1 | tee "$out/$1.txt" || status=1
}
case "${ONLY:-}" in
  "" | store-reads) run_k6 store-reads "${DURATION_STORE:-}" ;;
esac
case "${ONLY:-}" in
  "" | compras) run_k6 compras "${DURATION_COMPRAS:-}" ;;
esac

kill "$sampler" 2>/dev/null || true
echo "== postgres and redis after the runs"
{
  psql_q "select 'postgres: xact_commit=' || xact_commit || ' blks_hit=' || blks_hit || ' blks_read=' || blks_read || ' tup_returned=' || tup_returned || ' deadlocks=' || deadlocks from pg_stat_database where datname = 'encomendo'"
  psql_q "select 'postgres: connections now=' || count(*) from pg_stat_activity where datname = 'encomendo'"
  echo "redis: commands=$(redis info stats | tr -d '\r' | sed -n 's/^total_commands_processed://p') keys=$(redis dbsize | tr -d '\r') used_memory=$(redis info memory | tr -d '\r' | sed -n 's/^used_memory_human://p')"
} | tee "$out/engines.txt"
echo "== docker stats samples (every 20 s) are in test/load/results/stats.txt"

if [ "$status" -ne 0 ]; then
  echo "run.sh: a k6 threshold failed or a script errored (see above)" >&2
fi
exit "$status"
