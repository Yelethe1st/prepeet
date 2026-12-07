#!/bin/bash
# Runs once, when the data directory is first created (the postgres image's
# initdb hook), never again.
#
# Temporal gets its own role and its own two databases on this server.
# ADR-0007 gave Temporal a separate instance for three reasons: its schema
# tool expects ordinary ownership, which ADR-0002's forced row-level security
# would break; its write pattern; and its upgrade window. Separate databases
# owned by a separate role answer the first and third. The second is watched
# through ICT-16's latency metrics and host CPU, and ADR-0024's first growth
# step (managed PostgreSQL) is the remedy if it bites.
#
# The application's own roles are not made here: cmd/migrate creates them, as
# it does in every environment, so production does not differ in who owns what.
set -euo pipefail

: "${PREPEET_TEMPORAL_DB_PASSWORD:?set in /etc/prepeet/postgres.env}"

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
  -v password="$PREPEET_TEMPORAL_DB_PASSWORD" <<'SQL'
CREATE ROLE temporal LOGIN PASSWORD :'password';
CREATE DATABASE temporal OWNER temporal;
CREATE DATABASE temporal_visibility OWNER temporal;
SQL
