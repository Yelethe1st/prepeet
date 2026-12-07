#!/bin/bash
# The backup service's healthcheck: healthy while the last successful base
# backup is under 26 hours old. Nightly plus two hours of slack, so one slow
# night does not alarm and one missed night does.
set -euo pipefail

last=$(cat /var/lib/backup/last-success 2>/dev/null || echo 0)
age=$(($(date -u +%s) - last))
if [ "$age" -gt $((26 * 3600)) ]; then
  echo "the last base backup succeeded $((age / 3600)) hours ago" >&2
  exit 1
fi
