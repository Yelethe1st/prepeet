#!/bin/bash
# Restore PostgreSQL from the object store to a point in time (ADR-0024).
#
# Runs inside the postgres image, against an EMPTY data directory, with the
# same postgres.env the server uses:
#
#   docker compose run --rm --no-deps --entrypoint /usr/local/bin/restore.sh \
#     postgres '2026-12-07 18:30:00+00'
#
# Fetches the latest base backup taken before the target, then lets
# PostgreSQL replay archived WAL up to the target time and promote. Leave the
# target off to replay everything archived, which is the recovery from a lost
# host. The monthly rehearsal runs exactly this, and its measured time goes
# into docs/operations/disaster-recovery.md.
set -euo pipefail

target="${1:-}"
: "${PGDATA:?the postgres image sets PGDATA}"

if [ -n "$(ls -A "$PGDATA" 2>/dev/null)" ]; then
  echo "restore: $PGDATA is not empty; restore only into an empty data directory" >&2
  exit 1
fi

mkdir -p "$PGDATA"
chown postgres:postgres "$PGDATA"
chmod 0700 "$PGDATA"

started=$(date -u +%s)
echo "restore: fetching the latest base backup"
gosu postgres wal-g backup-fetch "$PGDATA" LATEST

{
  echo "restore_command = '/usr/local/bin/wal-g wal-fetch %f %p'"
  if [ -n "$target" ]; then
    echo "recovery_target_time = '$target'"
  fi
  echo "recovery_target_action = 'promote'"
} >>"$PGDATA/postgresql.auto.conf"
gosu postgres touch "$PGDATA/recovery.signal"

echo "restore: replaying WAL${target:+ to $target}"
gosu postgres pg_ctl -D "$PGDATA" -w -t 3600 start
# Wait for promotion, but stop if the server does: PostgreSQL shuts down when
# the archive ends before the target (a target later than the last archived
# WAL, which archive_timeout bounds at a minute), and waiting for a server
# that is gone would hang the restore with nothing said.
until gosu postgres psql -Atqc 'select not pg_is_in_recovery()' 2>/dev/null | grep -q t; do
  if ! gosu postgres pg_ctl -D "$PGDATA" status >/dev/null; then
    echo "restore: FAILED, PostgreSQL stopped during recovery; its log above says why" >&2
    echo "restore: a target after the last archived WAL cannot be reached" >&2
    exit 1
  fi
  sleep 1
done
gosu postgres pg_ctl -D "$PGDATA" -m fast stop

echo "restore: done in $(($(date -u +%s) - started)) seconds; start the stack as usual"
