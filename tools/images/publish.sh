#!/usr/bin/env bash
# Push the images `make build-images` built, and write the release that names
# them by digest (ADR-0024).
#
#   tools/images/publish.sh <registry> <tag> <release-file>
#   e.g. tools/images/publish.sh ghcr.io/owner 3f2c1ab release.env
#
# The tag is the commit, for a human finding an image; the release names the
# digest the registry answered with, which is what the host pulls. A tag can
# be moved, so nothing deploys by one.
set -euo pipefail

registry="${1:?usage: publish.sh <registry> <tag> <release-file>}"
tag="${2:?usage: publish.sh <registry> <tag> <release-file>}"
release="${3:?usage: publish.sh <registry> <tag> <release-file>}"

# Release variable and local image, in the release file's order.
images=(
  "PREPEET_API_IMAGE prepeet-api"
  "PREPEET_CONTENT_IMAGE prepeet-content"
  "PREPEET_INTELLIGENCE_IMAGE prepeet-intelligence"
  "PREPEET_MIGRATE_IMAGE prepeet-migrate"
  "PREPEET_POSTGRES_IMAGE prepeet-postgres"
  "PREPEET_WEB_IMAGE prepeet-web"
  "PREPEET_WORKER_IMAGE prepeet-worker"
)

: >"$release"
for entry in "${images[@]}"; do
  read -r variable name <<<"$entry"
  remote="$registry/$name"
  docker tag "$name:local" "$remote:$tag"
  # Retried, because GitHub's registry denies the first push of a package it
  # has just created to the workflow token that created it, then accepts the
  # same push moments later: on main, each run got one package further than
  # the last until every package existed. A push that is still denied after
  # the last attempt is a real refusal and fails the job.
  for attempt in 1 2 3 4; do
    if docker push --quiet "$remote:$tag" >/dev/null; then
      break
    fi
    if [ "$attempt" -eq 4 ]; then
      echo "publish: $remote:$tag was refused four times" >&2
      exit 1
    fi
    echo "publish: $remote:$tag was refused; trying again in $((attempt * 10))s" >&2
    sleep $((attempt * 10))
  done
  # The digest the registry stored, read back rather than computed locally:
  # it is the one a pull by digest will match.
  digest=$(docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$remote:$tag" \
    | grep "^$remote@" | head -n 1)
  if [ -z "$digest" ]; then
    echo "publish: the registry returned no digest for $remote:$tag" >&2
    exit 1
  fi
  echo "$variable=$digest" >>"$release"
  echo "published $digest"
done
