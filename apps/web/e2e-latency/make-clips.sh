#!/usr/bin/env bash
# The scripted candidate's voice, generated rather than committed.
#
# One WAV per line of answers.txt, in order, plus check.wav for the prepare
# screen's microphone check. Generated with macOS's own speech synthesiser so
# no recording of a person is kept in the repository and the clips are the
# same on every run of one machine. Any folder of WAV files works instead:
# point PREPEET_LATENCY_CLIPS at it.
#
# The same clips must be used for both arms, so a comparison is between
# interviewers rather than between candidates.

set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
out="${PREPEET_LATENCY_CLIPS:-$here/clips}"

if ! command -v say >/dev/null 2>&1; then
  echo "  make-clips needs macOS's say. Elsewhere, put check.wav and the"
  echo "  answer clips (01.wav, 02.wav, ...) in a folder and point"
  echo "  PREPEET_LATENCY_CLIPS at it."
  exit 1
fi

mkdir -p "$out"
render() {
  say --file-format=WAVE --data-format=LEI16@24000 -o "$1" "$2"
}

render "$out/check.wav" "Testing, one, two, three. Can you hear me clearly?"
n=0
while IFS= read -r line || [ -n "$line" ]; do
  [ -z "$line" ] && continue
  n=$((n + 1))
  render "$out/$(printf '%02d' "$n").wav" "$line"
done < "$here/answers.txt"

echo "  wrote check.wav and $n answer clips to $out"
