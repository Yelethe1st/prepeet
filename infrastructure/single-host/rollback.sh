#!/bin/bash
# Put the previous release back (ADR-0024): rollback is redeploying the
# previous digests. Run by deploy.sh when a release fails to come up, or by
# hand on the host:
#
#   sudo /opt/prepeet/rollback.sh
#
# Swaps the two files rather than copying one over the other, so running it a
# second time rolls forward again instead of losing the newer release.
set -euo pipefail

cd "$(dirname "$0")"

if [ ! -f release.previous.env ]; then
  echo "rollback: there is no previous release on this host" >&2
  exit 1
fi

mv release.env release.failed.env
mv release.previous.env release.env
mv release.failed.env release.previous.env

docker compose --env-file release.env -f compose.yaml up -d --remove-orphans --wait --wait-timeout 300
echo "rollback: running the previous release"
docker compose --env-file release.env -f compose.yaml ps
