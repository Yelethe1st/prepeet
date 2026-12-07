# single-host: production on one server

Production as [ADR-0024](../../docs/architecture/decisions/0024-one-host-in-germany-until-a-trigger-says-otherwise.md)
decided it: one Hetzner Cloud server in Germany running this compose file, with objects and database
backups in S3 `eu-central-1` (Frankfurt). This file is the runbook. What the compose file may contain is
held by `tools/singlehost`'s tests and `make check-single-host`, so a hurried edit cannot publish the
database or unpin an image.

| Path | What it is |
|---|---|
| `compose.yaml` | Every service, pinned. Ours come from `release.env`, by digest |
| `Caddyfile`, `livekit.yaml`, `otel/` | The edge, the media server and the telemetry collector |
| `postgres/` | The database image (PostgreSQL with WAL-G), first-start script, backup and restore |
| `temporal/` | Temporal's schema, applied on every deploy |
| `env/*.env.example` | One template per service for `/etc/prepeet/<service>.env` |
| `deploy.sh`, `rollback.sh` | Run on the host by the Deploy workflow, or by hand |
| `host/` | Server provisioning: cloud-init, the firewall, the internal certificates |

## Building the host, once

1. **Hetzner console.** Create a Cloud Firewall first, allowing inbound TCP 22, 80, 443 and 7881 and
   UDP 443, 3478 and 7882, and nothing else. Then create the server: Ubuntu 24.04, Falkenstein or
   Nuremberg, a 4 vCPU / 8 GB shared type, the firewall attached, the operator's SSH key, and
   `host/cloud-init.yaml` as user data (replace the deploy key line first). Conclude Hetzner's data
   processing agreement. Write the server type and monthly price into the table at the end.
2. **DNS.** Point the product name and the RTC name (for example `app.` and `rtc.`) at the server's
   address. Caddy obtains certificates on first start, so both must resolve before step 6.
3. **AWS, in `eu-central-1`.** Two buckets, versioned and encrypted: one for documents and media, one
   for database backups. Two IAM users, each with a policy naming only its bucket. Rotate both keys on
   a schedule; the host has no instance role.
4. **Firewall on the host.** After the first deploy has copied this directory to `/opt/prepeet` (or
   copy it by hand): `sudo install -m 0644 /opt/prepeet/host/nftables.conf /etc/nftables.conf && sudo
   systemctl enable --now nftables`. LiveKit's signalling port, 7880, is open only to containers.
5. **Secrets.** Render each `/etc/prepeet/<service>.env` from the SOPS file kept outside this
   repository (`sops -d`, with the operator's `age` key), using `env/*.env.example` for the names. Owner
   `root:docker`, mode `0640`, because `docker compose`, run as `deploy`, reads them. Then make the
   internal certificates: `sudo /opt/prepeet/host/pki.sh`.
6. **Registry.** The images are private in GitHub's registry: as `deploy`, `docker login ghcr.io` with
   a token that can only read packages.
7. **First deploy.** Run the Deploy workflow (below). The first start creates the databases, applies
   every migration, publishes content, sets up Temporal and its namespace, and takes the first base
   backup.
8. **Rehearse a restore** (below) on a second, throwaway server, and record its time in
   [disaster-recovery.md](../../docs/operations/disaster-recovery.md). ADR-0024 is not validated until this,
   the load test and RTC-01's media matrix have run against this host.

## Deploying

From the Actions tab, run **Deploy** with the commit to ship. It refuses a stale Go toolchain
(ADR-0026), fetches the release CI built and tested for that commit, copies this directory from the same
commit, and runs `deploy.sh`, which keeps the running release as `release.previous.env` and rolls back
by itself if the new one does not come up healthy.

By hand, on the host, the same thing is `/opt/prepeet/deploy.sh <release.env>`, and going back is
`/opt/prepeet/rollback.sh`. Rolling back code is safe after a migration because migrations are
expand-and-contract.

## Watching it

`docker compose --env-file release.env ps` in `/opt/prepeet` shows every service's health. The `backup`
service turns unhealthy when the last base backup is more than 26 hours old. Alerts that page somebody
wait on SEC-08's telemetry vendor; until then this is checked by hand, daily while students use it.

Temporal has no UI here and its port is not published, so look at workflows with the CLI inside the
compose network:
`docker compose --env-file release.env exec temporal temporal workflow list --address temporal:7233 -n prepeet-production`.

## Restoring the database

On a host whose database is lost, or a fresh one being rehearsed:

```sh
cd /opt/prepeet
docker compose --env-file release.env stop api worker agent content backup postgres
docker volume rm prepeet_postgres-data   # only on a host whose data is already gone
docker compose --env-file release.env run --rm --no-deps \
  --entrypoint /usr/local/bin/restore.sh postgres '2026-12-07 18:30:00+00'
docker compose --env-file release.env up -d --wait
```

Leave the time off to replay everything archived, which is the recovery from a lost host. A time later
than the last archived WAL cannot be reached; the archive is at most a minute behind.

## What it costs

| Since | Server type | Location | Monthly price | Notes |
|---|---|---|---|---|
| | | | | Filled in at purchase, then the bill for three months (ADR-0024's validation) |
