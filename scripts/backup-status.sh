#!/usr/bin/env bash
# Prints the age of the last base backup and of the WAL archive, and exits 1
# past 26 hours or 15 minutes: run it from cron or an uptime monitor on the
# production host. The check itself lives in the backup image
# (deploy/postgres/backup-status.sh), next to the state it reads.
#
# Usage: scripts/backup-status.sh [docker compose flags]
#   no flags   the production stack (deploy/.env.prod and docker-compose.prod.yml)
#   flags      are passed to `docker compose`, e.g. the drill's -f files
# Exit codes: 0 fine, 1 an alert, 2 the check could not run.
set -euo pipefail

root="$(git rev-parse --show-toplevel)"
if [ "$#" -eq 0 ]; then
  set -- --env-file "$root/deploy/.env.prod" -f "$root/deploy/docker-compose.prod.yml"
fi

exec docker compose "$@" exec -T backup /usr/local/bin/backup-status.sh
