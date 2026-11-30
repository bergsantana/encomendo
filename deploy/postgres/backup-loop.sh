#!/usr/bin/env bash
# The backup sidecar's entrypoint: one WAL-G base backup a day, at 03:30 in
# America/Sao_Paulo, plus one at once when none has ever succeeded (a new
# host has nothing to restore from until then). The WAL itself is archived by
# Postgres (archive_command), not by this script.
#
#   backup-loop.sh          run forever (the sidecar)
#   backup-loop.sh once     take one base backup now and exit (the drill, or by hand)
#
# Retention is not done here: the bucket's lock and lifecycle rule do it, and
# there is no `wal-g delete`, so a stolen backup token cannot erase backups
# (docs/operations/backup-restore.md).
set -euo pipefail

state_dir="${BACKUP_STATE_DIR:-/var/lib/backup}"
data_dir="${PGDATA:-/var/lib/postgresql/data}"
run_at="${BACKUP_RUN_AT:-03:30}"
retry_seconds="${BACKUP_RETRY_SECONDS:-600}"
tz="${BACKUP_TZ:-America/Sao_Paulo}"

# backup-push connects through the network as the backup role: it reads the
# files from the shared volume and only asks Postgres to start and stop the
# backup. Never the superuser, whatever the environment says.
export PGHOST="${PGHOST:-postgres}"
export PGUSER="${PGUSER:-encomendo_backup}"
export PGDATABASE="${PGDATABASE:-postgres}"
if [ "$PGUSER" != "encomendo_backup" ]; then
  echo "backup-loop: PGUSER must be encomendo_backup, not '$PGUSER'" >&2
  exit 1
fi
: "${PGPASSWORD:?backup-loop: PGPASSWORD is not set}"

log() { printf '%s backup-loop: %s\n' "$(date -u +%FT%TZ)" "$*"; }

# The key is a file the image reads itself; checking it here turns a missing
# secret into one clear line instead of a WAL-G stack trace.
if [ ! -r "${WALG_LIBSODIUM_KEY_PATH:?}" ]; then
  log "the key file $WALG_LIBSODIUM_KEY_PATH is missing or not readable by uid $(id -u)"
  exit 1
fi

take_backup() {
  log "base backup started"
  if wal-g backup-push "$data_dir"; then
    date +%s >"$state_dir/last-success.tmp"
    mv "$state_dir/last-success.tmp" "$state_dir/last-success"
    log "base backup finished"
    return 0
  fi
  log "base backup FAILED; retrying in ${retry_seconds}s"
  return 1
}

# The most recent run_at that is already in the past, as epoch seconds.
last_due() {
  local today now
  now="$(date +%s)"
  today="$(TZ="$tz" date -d "today $run_at" +%s)"
  if [ "$today" -le "$now" ]; then
    echo "$today"
  else
    TZ="$tz" date -d "yesterday $run_at" +%s
  fi
}

# Postgres may still be starting (or recovering) when the sidecar comes up.
wait_for_postgres() {
  until pg_isready -q -h "$PGHOST" -U "$PGUSER" -d "$PGDATABASE"; do
    sleep 5
  done
}

if [ "${1:-}" = "once" ]; then
  wait_for_postgres
  take_backup
  exit
fi

while true; do
  last=0
  [ -r "$state_dir/last-success" ] && last="$(cat "$state_dir/last-success")"
  if [ "$last" -lt "$(last_due)" ]; then
    wait_for_postgres
    take_backup || sleep "$retry_seconds"
  fi
  sleep 60
done
