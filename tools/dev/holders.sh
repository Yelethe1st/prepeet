#!/usr/bin/env bash
# Which processes from this checkout are holding the deployables' ports.
#
# PLT-01 asks that the whole stack start from one documented command. The
# failure that breaks that promise is a previous `make dev` still running: the
# new one cannot bind, one process exits, the trap takes the rest down, and the
# message blames a held port without saying the holder is its own predecessor.
# The stack outlives its parent whenever make is killed from another terminal,
# because Ctrl-C reaches the recipe's trap and an outside kill does not.
#
# Prints one "name port pid pgid cwd" row per holder, and nothing at all when
# the ports are clear, so callers can test for empty output.
#
# Two rules decide what counts, and both matter:
#
# A port is busy if connecting to it succeeds, not if lsof says so. lsof
# without elevated privileges silently omits processes owned by other users, so
# a check built on it reports "free" for ports that are not, which is worse
# than no check. lsof is used only to name a port already shown to be busy.
#
# A holder is ours only if its working directory is inside this checkout.
# Another project's server on 3000 is somebody else's, and a script that
# reported it because it recognised the number would invite a stop command to
# kill it.
set -euo pipefail

root=${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}

# name:port, the ports `make dev` binds. The containers' ports are
# local-ports' business, not this script's.
ports=(web:3000 api:8080 intelligence:50051)

listening() {
  # BSD nc wants -G, GNU nc wants -w; try both rather than detect.
  nc -z -G 1 127.0.0.1 "$1" >/dev/null 2>&1 ||
    nc -z -w 1 127.0.0.1 "$1" >/dev/null 2>&1
}

for entry in "${ports[@]}"; do
  name=${entry%%:*}
  port=${entry##*:}

  listening "$port" || continue

  for pid in $(lsof -nP -iTCP:"$port" -sTCP:LISTEN -t 2>/dev/null || true); do
    cwd=$(lsof -a -p "$pid" -d cwd -F n 2>/dev/null | sed -n 's/^n//p' | head -1)
    case "$cwd" in
      "$root" | "$root"/*) ;;
      *) continue ;;
    esac

    # The group, not just the pid: `make dev` starts four subshells that each
    # start a child, so stopping only the listeners leaves the shells that
    # spawned them alive.
    pgid=$(ps -o pgid= -p "$pid" 2>/dev/null | tr -d ' ')
    [ -n "$pgid" ] || continue

    printf '%s %s %s %s %s\n' "$name" "$port" "$pid" "$pgid" "$cwd"
  done
done
