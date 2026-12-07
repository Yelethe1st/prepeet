#!/bin/bash
# The nightly base backup (ADR-0024), run by the backup service.
#
# WAL is archived continuously by the server's archive_command; a base backup
# is what a restore replays that WAL onto, so without a recent one recovery
# means replaying every segment since the first. One is taken at start when
# none has succeeded yet, so a new host is recoverable from its first hour,
# then nightly at 02:30 UTC, outside student hours.
#
# Each success is written to /var/lib/backup/last-success, which
# backup-fresh.sh reads as the service's healthcheck: a backup that stopped
# turns the service unhealthy instead of failing silently.
set -euo pipefail

export PGHOST=postgres PGPORT=5432 PGUSER="${POSTGRES_USER:-postgres}" PGDATABASE=postgres
export PGPASSWORD="${POSTGRES_PASSWORD:?set in /etc/prepeet/postgres.env}"

state=/var/lib/backup
mkdir -p "$state"
chown postgres "$state"

# How many full backups to keep. Older ones, and the WAL only they need, are
# deleted after each success, so the bucket does not grow without bound.
retain="${PREPEET_BACKUP_RETAIN_FULL:-14}"

backup() {
  echo "backup: starting a base backup"
  if gosu postgres wal-g backup-push "$PGDATA"; then
    date -u +%s >"$state/last-success"
    gosu postgres wal-g delete retain FULL "$retain" --confirm
    echo "backup: done, keeping the last $retain"
  else
    echo "backup: FAILED; the healthcheck will report it once the last success is 26 hours old" >&2
  fi
}

seconds_until_next_run() {
  local now next
  now=$(date -u +%s)
  next=$(date -u -d 'today 02:30' +%s)
  if [ "$next" -le "$now" ]; then
    next=$(date -u -d 'tomorrow 02:30' +%s)
  fi
  echo $((next - now))
}

if [ ! -s "$state/last-success" ]; then
  backup
fi

while :; do
  sleep "$(seconds_until_next_run)"
  backup
done
