#!/bin/bash
# The certificates for the worker's hop to the intelligence plane, made once
# when the host is built (ADR-0024).
#
#   sudo ./pki.sh
#
# That hop carries interview briefs out and transcripts back, so production
# refuses it in plaintext (platform/config). On one host it never leaves the
# compose network, but mutual TLS costs one script and keeps the platform's
# rule true without an exception for this deployment. A private authority,
# because nothing outside the host ever validates these.
#
# Each key is owned by the user its container runs as: 10001 in the
# intelligence image, 65532 (distroless nonroot) in the worker's.
set -euo pipefail

root=/etc/prepeet/pki
days=825
umask 077
mkdir -p "$root/ca" "$root/intelligence" "$root/worker"

if [ -f "$root/ca/ca.key" ]; then
  echo "pki: an authority already exists in $root/ca; remove it deliberately to start again" >&2
  exit 1
fi

openssl req -x509 -new -nodes -newkey ec -pkeyopt ec_paramgen_curve:P-256 \
  -keyout "$root/ca/ca.key" -out "$root/ca/ca.crt" -days "$days" \
  -subj "/CN=prepeet production internal authority"

issue() {
  local name=$1 dir=$2 usage=$3 san=$4
  openssl req -new -nodes -newkey ec -pkeyopt ec_paramgen_curve:P-256 \
    -keyout "$dir/$name.key" -out "$dir/$name.csr" -subj "/CN=$name"
  printf 'extendedKeyUsage=%s\n%s' "$usage" "$san" >"$dir/$name.ext"
  openssl x509 -req -in "$dir/$name.csr" -CA "$root/ca/ca.crt" -CAkey "$root/ca/ca.key" \
    -CAcreateserial -out "$dir/$name.crt" -days "$days" -extfile "$dir/$name.ext"
  rm "$dir/$name.csr" "$dir/$name.ext"
}

issue server "$root/intelligence" serverAuth "subjectAltName=DNS:intelligence"
issue client "$root/worker" clientAuth ""

cp "$root/ca/ca.crt" "$root/intelligence/ca.crt"
cp "$root/ca/ca.crt" "$root/worker/ca.crt"

chown -R 10001:10001 "$root/intelligence"
chown -R 65532:65532 "$root/worker"
chmod 0500 "$root/intelligence" "$root/worker"
chmod 0400 "$root"/intelligence/* "$root"/worker/*

echo "pki: issued; valid for $days days, renew before $(date -u -d "+$days days" +%F)"
