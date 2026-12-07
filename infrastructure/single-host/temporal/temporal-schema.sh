#!/bin/sh
# Temporal's schema, set up once and moved forward on every deploy.
#
# Temporal's own tool against its own two databases, which postgres/init
# created with the temporal role as owner. setup-schema at version 0.0 only
# creates the version table when it is absent, and update-schema applies what
# is newer than the version recorded, so running this on every deploy is safe
# and is what moves the schema when the server image is bumped.
set -eu

tool() {
  temporal-sql-tool --plugin postgres12 --ep postgres -p 5432 \
    -u "$POSTGRES_USER" --pw "$POSTGRES_PWD" --db "$1" "$2" "$3" "$4"
}

schema=/etc/temporal/schema/postgresql/v12

tool temporal setup-schema -v 0.0
tool temporal update-schema -d "$schema/temporal/versioned"
tool temporal_visibility setup-schema -v 0.0
tool temporal_visibility update-schema -d "$schema/visibility/versioned"

echo "temporal schema is current"
