#!/usr/bin/env bash
# Prints how fresh the backups are and exits 1 when one of the two alerts
# fires. It runs inside the backup sidecar (scripts/backup-status.sh calls it
# through `docker compose exec`), where the state file, the WAL-G settings
# and the Postgres connection already are.
#
#   base backup older than 26 hours       the nightly job is not working
#   WAL waiting longer than 15 minutes    archiving stopped (bucket, token or key)
#
# Exit codes: 0 fine, 1 an alert, 2 the check itself could not run.
set -euo pipefail

state_dir="${BACKUP_STATE_DIR:-/var/lib/backup}"
data_dir="${PGDATA:-/var/lib/postgresql/data}"
max_backup_age="${BACKUP_MAX_AGE_SECONDS:-93600}" # 26 h: a day plus the time a backup takes
max_wal_age="${BACKUP_MAX_WAL_AGE_SECONDS:-900}"  # 15 min: three archive_timeouts
export PGHOST="${PGHOST:-postgres}" PGUSER="${PGUSER:-encomendo_backup}" PGDATABASE="${PGDATABASE:-postgres}"

now="$(date +%s)"
status=0

# Base backups.
if [ -r "$state_dir/last-success" ]; then
  age=$((now - $(cat "$state_dir/last-success")))
  echo "base backup: last success $((age / 3600)) h $((age % 3600 / 60)) min ago (limit $((max_backup_age / 3600)) h)"
  if [ "$age" -gt "$max_backup_age" ]; then
    echo "ALERT: the last base backup is too old" >&2
    status=1
  fi
else
  echo "ALERT: no base backup has ever succeeded" >&2
  status=1
fi

# WAL. Idle databases make no WAL, so "the last archive is old" is not an
# alert by itself; a segment that is ready and still not archived is. Postgres
# marks it with a .ready file until wal-g wal-push has stored it.
oldest_ready="$(find "$data_dir/pg_wal/archive_status" -name '*.ready' -printf '%T@\n' 2>/dev/null | sort -n | head -n 1 || true)"
if [ -n "$oldest_ready" ]; then
  wait_seconds=$((now - ${oldest_ready%.*}))
  echo "wal: the oldest segment still waiting to be archived has waited $((wait_seconds / 60)) min (limit $((max_wal_age / 60)) min)"
  if [ "$wait_seconds" -gt "$max_wal_age" ]; then
    echo "ALERT: WAL archiving is behind" >&2
    status=1
  fi
else
  echo "wal: nothing waiting to be archived"
fi

# Informational: what Postgres and the bucket last saw. A failure that is
# newer than the last success means archiving is broken right now.
if archiver="$(psql -qAt -F '|' -c "SELECT coalesce(last_archived_wal, '-'), coalesce(to_char(last_archived_time, 'YYYY-MM-DD HH24:MI:SS TZ'), '-'), failed_count, (last_failed_time > coalesce(last_archived_time, '-infinity'))::int FROM pg_stat_archiver" 2>/dev/null)"; then
  IFS='|' read -r last_wal last_time failed failing <<<"$archiver"
  echo "wal: last archived $last_wal at $last_time ($failed failures in total)"
  if [ "${failing:-0}" = "1" ]; then
    echo "ALERT: the latest WAL archive attempt failed" >&2
    status=1
  fi
else
  echo "could not read pg_stat_archiver as $PGUSER" >&2
  status=2
fi
wal-g wal-show 2>&1 | sed 's/^/wal-show: /' || true

exit "$status"
