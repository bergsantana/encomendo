#!/usr/bin/env bash
# The restore drill: proves that what the backup sidecar and the archive
# produce can be turned back into a working database at a chosen minute.
# Everything runs on a throwaway stack of its own (Silo as the S3 bucket, a
# throwaway key, nothing published on the host) and is torn down at the end,
# volumes included. Docs and measured times: docs/operations/backup-restore.md.
#
#   scripts/backup-drill.sh
#
# What it does: builds the backup image, migrates a database, seeds orders,
# lets the sidecar take a base backup, writes more orders, notes the time T,
# writes still more, archives the WAL, restores into a scratch server at T
# and checks the result (migration version, order count at T, RLS forced,
# roles). Needs Docker with Compose v2 and about 5 GB of disk.
#
# KEEP=1 leaves the stack up after a run, for looking around; remove it with
#   COMPOSE_PROJECT_NAME=<the project it printed> docker compose ... down -v
set -euo pipefail

root="$(git rev-parse --show-toplevel)"
cd "$root"

name="$(basename "$root" | tr '[:upper:]' '[:lower:]' | tr -c 'a-z0-9\n' '-')"
export COMPOSE_PROJECT_NAME="${DRILL_PROJECT:-enc-drill-$name}"

# Local only. The cleanup below runs `down --volumes`, so it must never be able
# to reach a real stack: refuse before anything is created, and before the
# cleanup trap exists, so a refusal tears nothing down.
refuse() { printf 'backup-drill: refusing to run: %s\n' "$*" >&2; exit 2; }
case "$COMPOSE_PROJECT_NAME" in
  enc-drill-*) ;;
  *) refuse "the compose project must be named enc-drill-*, not '$COMPOSE_PROJECT_NAME' (DRILL_PROJECT)" ;;
esac
[ -z "${DOCKER_HOST:-}" ] || refuse "DOCKER_HOST is set ($DOCKER_HOST); the drill only runs on the local Docker engine"
[ "$(docker context show)" = "default" ] || refuse "Docker context is '$(docker context show)', not 'default'"
project_label="label=com.docker.compose.project=$COMPOSE_PROJECT_NAME"
if [ -n "$(docker ps -aq --filter "$project_label")$(docker volume ls -q --filter "$project_label")" ]; then
  refuse "compose project $COMPOSE_PROJECT_NAME already has containers or volumes; remove them or pick another DRILL_PROJECT"
fi
work="$(mktemp -d)"

# The base stack plus the backup overlay. The overlay only reads this file's
# throwaway key, so a drill can never touch a real key or bucket.
export WALG_KEY_FILE="$work/walg.key"
compose=(docker compose -f deploy/docker-compose.yml -f deploy/docker-compose.backup.yml)

orders_before=1000 # seeded before the base backup
orders_to_t=500    # written after the base backup, before T
orders_after_t=300 # written after T: must NOT be in the restored database

started_ms=0
now_ms() { echo $(($(date +%s%N) / 1000000)); }
step() { printf '\n==> %s\n' "$*"; started_ms="$(now_ms)"; }
declare -A took
# done_step NAME: records how long the step since step() took, in ms.
done_step() { took[$1]=$(($(now_ms) - started_ms)); printf '    %s: %s s\n' "$1" "$(awk "BEGIN{printf \"%.1f\", ${took[$1]}/1000}")"; }
fail() { printf '\nDRILL FAILED: %s\n' "$*" >&2; exit 1; }
# quiet COMMAND...: runs it silently and shows its output only when it fails.
quiet() {
  local out
  out="$("$@" 2>&1)" || { printf '%s\n' "$out" >&2; fail "failed: $*"; }
}

cleanup() {
  local status=$?
  if [ "${KEEP:-0}" = "1" ]; then
    echo "KEEP=1: the stack stays up as project $COMPOSE_PROJECT_NAME (exit $status; key in $work)"
    return
  fi
  echo "tearing down $COMPOSE_PROJECT_NAME (volumes included)"
  "${compose[@]}" --profile restore down --volumes --remove-orphans --timeout 5 >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
# Ctrl-C or a CI cancel still tears the stack down: bash runs the EXIT trap on exit.
trap 'exit 130' INT TERM

# sql DB [psql args]: runs as the superuser on the stack's Postgres, which is
# the drill's own throwaway one. The statement comes on stdin.
sql() { "${compose[@]}" exec -T postgres psql -U postgres -d "$1" -v ON_ERROR_STOP=1 -qAt "${@:2}"; }
rsql() { "${compose[@]}" exec -T restore psql -U postgres -d "$1" -v ON_ERROR_STOP=1 -qAt "${@:2}"; }

# wait_for DESCRIPTION SECONDS COMMAND...
wait_for() {
  local what=$1 limit=$2 waited=0
  shift 2
  until "$@" >/dev/null 2>&1; do
    [ "$waited" -lt "$limit" ] || fail "timed out after ${limit}s waiting for $what"
    sleep 1
    waited=$((waited + 1))
  done
}

seed_orders() { # seed_orders COUNT
  # Orders straight into the table as the superuser. replica mode skips the
  # foreign keys and triggers on purpose: the drill counts rows, it does not
  # need a store behind each one.
  sql encomendo <<SQL
SET session_replication_role = replica;
INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version, status_key,
                    delivery_date, assembly_days, safety_margin_days, deposit_percent, currency,
                    subtotal_cents, handover, tracking_token_hash)
SELECT '00000000-0000-0000-0000-00000000d111', gen_random_uuid(),
       (SELECT coalesce(max(number), 0) FROM orders) + g,
       gen_random_uuid(), gen_random_uuid(), 1, 'drill', current_date + 30, 2, 1, 30, 'BRL',
       10000, 'pickup', sha256(gen_random_uuid()::text::bytea)
FROM generate_series(1, $1) g;
SQL
}

latest_migration() {
  local last
  last="$(find backend/internal/adapter/postgres/migrations -name '[0-9]*.sql' -printf '%f\n' | sort | tail -n 1)"
  echo $((10#${last%%_*}))
}

total_start_ms="$(now_ms)"

# ---------------------------------------------------------------------------
step "static checks"
# Retention is the bucket's job; nothing here may delete a backup.
if grep -rnE '^[^#]*wal-g +delete' deploy scripts/backup-status.sh >/dev/null; then
  fail "something runs the WAL-G delete command; retention is the bucket's lock and lifecycle rule"
fi
# The key is generated here and only ever a file.
openssl rand -hex 32 >"$WALG_KEY_FILE"
chmod 0444 "$WALG_KEY_FILE" # the throwaway key is read by uid 999 inside the containers
key="$(cat "$WALG_KEY_FILE")"
done_step static

# ---------------------------------------------------------------------------
step "build the backup image and the migrate image"
quiet "${compose[@]}" build postgres migrate
done_step build

# ---------------------------------------------------------------------------
step "start Silo and create the bucket, then Postgres with WAL archiving on"
# The bucket first: an archive_command with no bucket fails and is retried,
# which would show up as failures in the archiver's statistics.
quiet "${compose[@]}" up -d --wait minio
quiet "${compose[@]}" exec -T minio sh -c \
  'mcli alias set l http://localhost:9000 "$MINIO_ROOT_USER" "$MINIO_ROOT_PASSWORD" >/dev/null && mcli mb --ignore-existing l/encomendo-backups'
quiet "${compose[@]}" up -d --wait postgres
# Log who connects, so the drill can see which role the backup used.
sql postgres -c "ALTER SYSTEM SET log_connections = on" -c "SELECT pg_reload_conf()" >/dev/null
done_step stack_up

# ---------------------------------------------------------------------------
step "migrate and seed $orders_before orders"
quiet "${compose[@]}" run --rm --no-deps -T migrate
seed_orders "$orders_before"
done_step migrate_and_seed

# ---------------------------------------------------------------------------
step "the sidecar takes the first base backup (as encomendo_backup)"
quiet "${compose[@]}" up -d backup
wait_for "the base backup" 300 "${compose[@]}" exec -T backup test -s /var/lib/backup/last-success
done_step base_backup

step "a backup as the superuser is refused by the script, and the role is as small as promised"
if "${compose[@]}" exec -T -e PGUSER=postgres backup /usr/local/bin/backup-loop.sh once >/dev/null 2>&1; then
  fail "backup-loop.sh ran as the postgres superuser"
fi
role="$(sql postgres -c "SELECT concat(rolsuper::int, rolreplication::int, rolbypassrls::int, rolcreatedb::int, rolcreaterole::int) FROM pg_roles WHERE rolname = 'encomendo_backup'")"
[ "$role" = "00000" ] || fail "encomendo_backup has a privilege it should not (super, replication, bypassrls, createdb, createrole = $role)"
as_backup="$("${compose[@]}" logs --no-log-prefix postgres | grep -c 'connection authorized: user=encomendo_backup' || true)"
[ "$as_backup" -ge 1 ] || fail "the log shows no connection as encomendo_backup"
as_super="$("${compose[@]}" logs --no-log-prefix postgres | grep 'connection authorized: user=postgres' | grep -c 'host=' || true)"
[ "$as_super" -eq 0 ] || fail "something connected as postgres over the network"
echo "    the base backup connected as encomendo_backup ($as_backup connections); none as postgres over the network"
done_step role_checks

# ---------------------------------------------------------------------------
step "write $orders_to_t orders, note time T, then $orders_after_t more"
seed_orders "$orders_to_t"
IFS='|' read -r target_time count_at_t < <(sql encomendo -c "SELECT to_char(clock_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') || '+00', (SELECT count(*) FROM orders)")
echo "    T = $target_time, orders at T = $count_at_t"
sleep 2 # so no commit shares T's microsecond
seed_orders "$orders_after_t"
total_orders="$(sql encomendo -c "SELECT count(*) FROM orders")"
[ "$count_at_t" -eq $((orders_before + orders_to_t)) ] || fail "orders at T is $count_at_t"
[ "$total_orders" -eq $((orders_before + orders_to_t + orders_after_t)) ] || fail "orders in total is $total_orders"
db_size="$(sql postgres -c "SELECT pg_size_pretty(pg_database_size('encomendo'))")"
done_step writes

step "close and archive the WAL segment that holds them"
segment="$(sql postgres -c "SELECT pg_walfile_name(pg_current_wal_lsn())")"
sql postgres -c "SELECT pg_switch_wal()" >/dev/null
wal_archived() { [ "$(sql postgres -c "SELECT last_archived_wal >= '$segment' FROM pg_stat_archiver")" = t ]; }
wait_for "WAL segment $segment to be archived" 120 wal_archived
failed_archives="$(sql postgres -c "SELECT failed_count FROM pg_stat_archiver")"
[ "$failed_archives" -eq 0 ] || fail "$failed_archives WAL archive attempts failed"
done_step wal_archive

step "backup-status.sh: fine now, and an alert when a limit is crossed"
scripts/backup-status.sh -f deploy/docker-compose.yml -f deploy/docker-compose.backup.yml
if "${compose[@]}" exec -T -e BACKUP_MAX_AGE_SECONDS=0 backup /usr/local/bin/backup-status.sh >/dev/null 2>&1; then
  fail "backup-status.sh did not alert on a base backup older than its limit"
fi
done_step status

step "encrypted in the bucket: a different key cannot read the backup"
openssl rand -hex 32 >"$work/wrong.key"
chmod 0444 "$work/wrong.key"
# WAL-G retries a part it cannot decrypt for minutes, so the fetch is killed
# after 15 s; what counts is that it never succeeds and says why.
wrong_log="$work/wrong-key.log"
if "${compose[@]}" --profile restore run --rm --no-deps -T --user postgres --entrypoint bash \
  -v "$work/wrong.key:/wrong.key:ro" -e WALG_LIBSODIUM_KEY_PATH=/wrong.key restore -c \
  'mkdir /tmp/wrong && timeout -s KILL 15 wal-g backup-fetch /tmp/wrong LATEST' >"$wrong_log" 2>&1; then
  fail "a backup was read with the wrong key: it is not encrypted"
fi
grep -q 'corrupted chunk' "$wrong_log" || { cat "$wrong_log" >&2; fail "the wrong key failed, but not by failing to decrypt"; }
done_step encryption_check

# ---------------------------------------------------------------------------
step "restore: fetch the latest base backup into an empty scratch volume"
# The fetch's output is kept for the failure message only: it is long.
fetch_log="$work/fetch.log"
"${compose[@]}" --profile restore run --rm --no-deps -T --user postgres --entrypoint bash \
  -e "TARGET=$target_time" restore -euo pipefail -c '
    wal-g backup-fetch "$PGDATA" LATEST
    touch "$PGDATA/recovery.signal"
    {
      echo "restore_command = '"'"'wal-g wal-fetch %f %p'"'"'"
      echo "recovery_target_time = '"'"'$TARGET'"'"'"
      echo "recovery_target_action = '"'"'promote'"'"'"
    } >>"$PGDATA/postgresql.auto.conf"' >"$fetch_log" 2>&1 || { cat "$fetch_log" >&2; fail "wal-g backup-fetch failed"; }
done_step restore_fetch

step "restore: replay the WAL up to T and promote"
quiet "${compose[@]}" --profile restore up -d restore
wait_for "the restored server to accept connections" 300 \
  "${compose[@]}" exec -T restore pg_isready -h /var/run/postgresql -U postgres
recovered() { [ "$(rsql postgres -c 'SELECT pg_is_in_recovery()')" = f ]; }
wait_for "recovery to end" 300 recovered
done_step restore_recovery

# ---------------------------------------------------------------------------
step "checks on the restored database"
want_version="$(latest_migration)"
got_version="$(rsql encomendo -c "SELECT max(version_id) FROM goose_db_version WHERE is_applied")"
[ "$got_version" -eq "$want_version" ] || fail "goose version is $got_version, the latest migration is $want_version"
echo "    goose version $got_version = the latest migration file"

got_orders="$(rsql encomendo -c "SELECT count(*) FROM orders")"
[ "$got_orders" -eq "$count_at_t" ] || fail "orders are $got_orders, want $count_at_t (the count at T); the $orders_after_t written after T leaked in or are missing"
echo "    orders: $got_orders = the count at T ($total_orders were written in all)"

# The same tenant-table rule as backend/test/integration/rls (refresh_tokens is
# the one table kept out of it there too).
loose="$(rsql encomendo -c "SELECT coalesce(string_agg(c.relname, ', '), '') FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = 'public' AND c.relkind = 'r'
    AND (c.relname = 'tenants' OR EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped))
    AND c.relname <> 'refresh_tokens' AND NOT (c.relrowsecurity AND c.relforcerowsecurity)")"
[ -z "$loose" ] || fail "tenant tables without forced RLS: $loose"
tenant_tables="$(rsql encomendo -c "SELECT count(*) FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id'
  WHERE c.relkind = 'r' AND c.relforcerowsecurity")"
[ "$tenant_tables" -ge 10 ] || fail "only $tenant_tables tables with forced RLS; the check looks at the wrong thing"
echo "    RLS enabled and forced on all $tenant_tables tenant tables"

# New volumes get the builtin C.UTF-8 locale, so text sorts by code point like
# the Alpine image the tests run on (deploy/README.md, "Backups").
provider="$(rsql postgres -c "SELECT concat(datlocprovider, ':', datlocale) FROM pg_database WHERE datname = 'encomendo'")"
[ "$provider" = "b:C.UTF-8" ] || fail "encomendo's locale is '$provider', want the builtin C.UTF-8 (b:C.UTF-8)"
echo "    default locale: builtin C.UTF-8"

roles="$(rsql postgres -c "SELECT string_agg(rolname, ' ' ORDER BY rolname) FROM pg_roles WHERE rolname IN
  ('encomendo_owner', 'encomendo_app', 'encomendo_platform', 'encomendo_store_fn', 'encomendo_webhook_fn',
  'encomendo_online_fn', 'encomendo_meta_fn', 'encomendo_billing_fn', 'encomendo_backup')")"
[ "$roles" = "encomendo_app encomendo_backup encomendo_billing_fn encomendo_meta_fn encomendo_online_fn encomendo_owner encomendo_platform encomendo_store_fn encomendo_webhook_fn" ] || fail "roles are: $roles"
echo "    the nine roles exist: $roles"
done_step checks

# ---------------------------------------------------------------------------
step "the key never leaves its file"
leaks=0
for service in postgres backup; do
  id="$("${compose[@]}" ps -q "$service")"
  if docker inspect "$id" | grep -q "$key"; then echo "    the key is in the config of $service" >&2; leaks=$((leaks + 1)); fi
  if docker exec "$id" env | grep -q "$key"; then echo "    the key is in the environment of $service" >&2; leaks=$((leaks + 1)); fi
done
if "${compose[@]}" --profile restore logs --no-log-prefix 2>&1 | grep -q "$key"; then echo "    the key is in a log" >&2; leaks=$((leaks + 1)); fi
[ "$leaks" -eq 0 ] || fail "the key leaked $leaks times"
echo "    not in any container's config, environment or log"
done_step key_checks

# ---------------------------------------------------------------------------
total_ms=$(($(now_ms) - total_start_ms))
rto_ms=$((took[restore_fetch] + took[restore_recovery]))
secs() { awk "BEGIN{printf \"%.1f\", $1/1000}"; }
cat <<EOF

DRILL PASSED
  database size             $db_size ($total_orders orders)
  image build               $(secs "${took[build]}") s
  stack up                  $(secs "${took[stack_up]}") s
  migrate and seed          $(secs "${took[migrate_and_seed]}") s
  base backup               $(secs "${took[base_backup]}") s
  WAL archive               $(secs "${took[wal_archive]}") s
  restore: fetch            $(secs "${took[restore_fetch]}") s
  restore: replay to T      $(secs "${took[restore_recovery]}") s
  measured RTO (fetch+replay) $(secs "$rto_ms") s
  whole drill               $(secs "$total_ms") s
EOF
