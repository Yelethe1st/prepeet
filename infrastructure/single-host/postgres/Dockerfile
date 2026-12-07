# PostgreSQL with WAL-G, for the single host (ADR-0024).
#
# ADR-0001 promised point-in-time recovery. On one host that is WAL archived
# continuously to object storage plus a nightly base backup, and WAL-G does
# both from inside the server's own image: archive_command calls it, and the
# backup service runs this same image with backup-loop.sh as its entrypoint.
#
# Debian rather than Alpine because WAL-G's release binaries link glibc. Each
# binary is fetched by URL and checked against the sha256 its release
# publishes, so a replaced asset fails the build rather than shipping.
#
# Built from the repository root: docker build -f infrastructure/single-host/postgres/Dockerfile .

FROM postgres:17.7-bookworm@sha256:86e0b703649d7a792bd9243ee28afc9d8f7c6b2b5638077c9d6882d4d472bbfd AS fetch

ADD --checksum=sha256:ef16ca5fc079feab65c79cfdb75d80ce0d84622a3ab25b1fd2c8a3b9f1e0d9e5 \
    https://github.com/wal-g/wal-g/releases/download/v3.0.10/wal-g-pg-22.04-amd64 /wal-g-amd64
ADD --checksum=sha256:b137200f2adef0787ac5b460d0c2be56be0284811bbb42f5f8819daa82058223 \
    https://github.com/wal-g/wal-g/releases/download/v3.0.10/wal-g-pg-22.04-aarch64 /wal-g-arm64

FROM postgres:17.7-bookworm@sha256:86e0b703649d7a792bd9243ee28afc9d8f7c6b2b5638077c9d6882d4d472bbfd

# Set by BuildKit: amd64 on the Hetzner host, arm64 on a laptop rehearsing a
# restore. Only the matching binary is copied, so the image carries one.
ARG TARGETARCH
COPY --from=fetch --chmod=755 /wal-g-${TARGETARCH} /usr/local/bin/wal-g
COPY --chmod=755 infrastructure/single-host/postgres/backup-loop.sh /usr/local/bin/backup-loop.sh
COPY --chmod=755 infrastructure/single-host/postgres/backup-fresh.sh /usr/local/bin/backup-fresh.sh
COPY --chmod=755 infrastructure/single-host/postgres/restore.sh /usr/local/bin/restore.sh
