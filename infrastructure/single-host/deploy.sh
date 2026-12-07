#!/bin/bash
# Deploy a release on the production host (ADR-0024).
#
#   ./deploy.sh <release.env>
#
# Run by the Deploy workflow over SSH, from /opt/prepeet, after it has copied
# this directory from the commit being deployed and checked the release with
# `singlehost check-release`. Checked again here, because this is the last
# point before the running release is replaced.
#
# The running release is kept as release.previous.env, and rollback.sh puts it
# back. If the new one does not come up, it is put back here, automatically:
# migrations are expand-and-contract (deployment-topology.md), so the previous
# code runs against the schema this release left.
set -euo pipefail

cd "$(dirname "$0")"
new="${1:?usage: deploy.sh <release.env>}"

compose() {
  docker compose --env-file release.env -f compose.yaml "$@"
}

# Every image line names a digest, and nothing else is in the file.
if grep -v -E '^(#|$)' "$new" | grep -v -q -E '^PREPEET_[A-Z]+_IMAGE=[a-z0-9./_-]+@sha256:[0-9a-f]{64}$'; then
  echo "deploy: $new has a line that is not an image pinned by digest; refusing" >&2
  exit 1
fi

if [ -f release.env ]; then
  cp release.env release.previous.env
fi
cp "$new" release.env

echo "deploy: pulling"
compose pull --quiet

echo "deploy: starting"
if compose up -d --remove-orphans --wait --wait-timeout 300; then
  echo "deploy: up"
  compose ps
  exit 0
fi

echo "deploy: the release did not come up healthy" >&2
compose ps >&2 || true
if [ -f release.previous.env ]; then
  echo "deploy: putting the previous release back" >&2
  ./rollback.sh >&2
fi
exit 1
