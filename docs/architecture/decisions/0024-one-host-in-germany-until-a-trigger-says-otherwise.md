# ADR-0024: Production runs as one container set on one host in Germany, until a trigger says otherwise

**Status:** Accepted, with its validation owed (see Implementation notes)  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05, provider decided 2026-12-07  
**Review date:** 2027-06-05  
**Supersedes:** The Compute, Database, Secrets and Edge rows of [ADR-0001](0001-hosting-platform-and-regional-topology.md)'s service table, its first region, and the region its residency commitment names  
**Superseded by:** None

Amends [ADR-0007](0007-durable-execution-with-self-hosted-temporal.md) (where Temporal's database runs)
and [ADR-0012](0012-livekit-carries-live-voice.md) (where LiveKit runs). Keeps ADR-0001's residency
commitment, that every stored copy of candidate data stays in one region, and its point-in-time
recovery; changes which region that is.

## Context

ADR-0001 chose ECS on Fargate in `eu-west-2`, multi-AZ RDS, Secrets Manager with KMS, and CloudFront
with WAF. That is a sound shape for a staffed team selling screening to employers. It is the wrong
shape for where the product is now:

- **One person deploys and runs it**, and practice mode for that person and their students comes
  first ([ADR-0025](0025-practice-first-operating-profile.md)).
- **Cost is the binding constraint.** Fargate bills per task per service, and a private-subnet design
  adds a load balancer and NAT gateway with fixed hourly charges before a single interview runs.
  Multi-AZ RDS plus a second instance for Temporal (ADR-0007) doubles the database bill again.
- **LiveKit fits Fargate badly.** LiveKit's self-hosting docs recommend host networking for
  containerised deployments and advertise a UDP port range for media. Fargate offers only `awsvpc`
  networking and needs every exposed port declared in the task definition. The media server is the one
  component that most wants a plain VM.
- **The code is already portable.** Every deployable is a container configured by environment. The
  object store adapter speaks the S3 API. The Go module imports no AWS service other than S3 (verified
  in `go.mod`: no Secrets Manager or KMS client). State lives only in PostgreSQL and the object store.

## Decision

### Shape

Production is **one Linux VM running the container set with Docker Compose.** The compose file in
`infrastructure/single-host/` is the deployment description.

| Service | Notes |
|---|---|
| `caddy` | Public entry on 80/443, automatic TLS, reverse proxy to `web` and `api` |
| `web`, `api`, `worker`, `intelligence`, `agent` | The existing images, pinned by digest |
| `migrate` | One-shot, runs before `api` starts |
| `postgres` | One server with two databases, `prepeet` and `temporal`, each with its own roles; ADR-0002's RLS and roles unchanged |
| `temporal` | Self-hosted as ADR-0007 decided, on its own database on the shared server; its UI is reached only through an SSH tunnel |
| `livekit` | Host networking; UDP media in single-port mode or a narrow range; TCP 7881 fallback; TURN on UDP 3478 and TLS 5349, because 443 belongs to Caddy |
| `otel-collector` | Receives traces and metrics; exporter vendor still deferred under SEC-08, as ADR-0001 left it |
| `backup` | WAL archiving and scheduled base backups to the object store |

**Starting size: 4 vCPU, 8 GB RAM, at least 80 GB SSD.** This is an estimate, not a measurement. It is
confirmed or corrected with `tools/load-test` before students are invited.

### Provider and region: Hetzner Cloud, Germany

**The host is a Hetzner Cloud server in Falkenstein (`fsn1`) or Nuremberg (`nbg1`).** Both are in
Germany, and the choice between them is whichever has the server type available at purchase.

This was the alternative the proposed version of this ADR named and set aside, because Hetzner has no
UK location. It is chosen deliberately, with what that costs stated here rather than discovered:

- **The region moves from London to Germany.** ADR-0001's residency commitment was that stored
  candidate data stays in the tenant's region. That holds, with the region now Germany:
  the host, the database, the object store and the backups are all there. `DefaultRegion` in
  `internal/identity` becomes `eu-central-1`, the label for where a tenant's data is stored.
- **This is a transfer of UK candidates' data to the EEA,** which UK GDPR permits because the UK's
  adequacy regulations cover the EEA. No candidate-facing copy in the product today promises UK
  storage (checked: nothing in `apps/web` says so). Any copy that states a location must say Germany,
  and the screening legal brief records the change for counsel.
- **Hetzner is a sub-processor** and its data processing agreement is concluded at purchase.

The criteria the proposed version set still apply, and Hetzner meets them: a KVM VM with root access,
a public IPv4 address, inbound UDP, a provider firewall (Hetzner Cloud Firewall) in front of the host's
own `nftables`, snapshots and backups, a data processing agreement, and an API with an OpenTofu and
Terraform provider so the host can be rebuilt from code.

**Server type: a shared-vCPU 4 vCPU / 8 GB type, by default the CPX class, CX if available.**
Prices changed in 2026 and third-party listings disagree, so none is recorded here as fact; the price
at purchase is written into the runbook and compared with the bill for three months, as Validation
says. As an order of magnitude, listings after Hetzner's June 2026 price change put 4 vCPU / 8 GB shared
types between about €9 and €36 a month, and the dedicated-vCPU CCX13 (2 vCPU / 8 GB) at about €43. A
dedicated type is the remedy if `tools/load-test` shows media contending with noisy neighbours.

### Object storage

The S3 API stays the contract. **Default: S3 in `eu-central-1`, Frankfurt,** in the same jurisdiction
as the host, because the adapter and its integration suite were proven against real S3 semantics
(ADR-0001), versioning is available, and at practice volumes the cost is pay-per-gigabyte. Access uses
an IAM user whose policy is limited to the production buckets, with keys rotated on a schedule,
because a VM outside AWS has no instance role.

**Hetzner Object Storage**, in the same German sites, may replace it if it passes
`services/platform/platform/objectstore`'s integration suite, including `ListMultipartUploads`, which
is why ADR-0001 rejected MinIO. Hetzner's documentation refers to listing incomplete multipart uploads,
which is encouraging and is not the suite passing. Moving would put everything with one provider under
one agreement.

### Database and recovery

PostgreSQL runs in a container with WAL archiving and base backups to the object store, so ADR-0001's
point-in-time recovery holds. The tool (WAL-G or pgBackRest) is chosen in the implementing work by
running a restore, not by preference. A restore is rehearsed before the first student session and
monthly after that, and the measured recovery time is written into
[disaster-recovery.md](../../operations/disaster-recovery.md).

### Secrets

ADR-0001's Secrets Manager with KMS is replaced by one environment file per service on the host,
rendered from a SOPS file encrypted with `age` and kept outside this repository. No secret is baked into
an image or written into the compose file.

### Edge

Caddy terminates TLS. CloudFront and WAF are dropped. Rate limiting already lives in PostgreSQL
(ADR-0006). A CDN in front of `web` is optional and, if used, is disclosed as a sub-processor; it is
never in front of the media path.

### Delivery

CI already builds images and checks their digests. It pushes them to a registry, and a deploy updates
the digests in the compose file and runs `docker compose up -d`. Rollback is redeploying the previous
digests. The OS takes security updates automatically, and reboots are scheduled outside student hours.

### What does not change

Local development (PostgreSQL, LocalStack, Temporal and LiveKit in containers) is unchanged. Production
data never reaches staging or local environments. Staging, when needed, is the same compose file on a
smaller VM.

### When to grow, each step its own ADR

| Trigger | Step |
|---|---|
| A rehearsed restore takes longer than the recovery time students or buyers accept, or the database contends for CPU with media | Move PostgreSQL to a managed service in the same region |
| Concurrent interviews approach the measured single-host ceiling, or audio degrades under load | Move `livekit` and `agent` to their own host |
| More than about three hosts, or zero-downtime deploys become a requirement | Adopt an orchestrator (ECS on EC2, Kubernetes or Nomad), reusing the same images |
| A buyer or regulator requires UK residency | A UK host and region as a peer, per ADR-0001's expansion path, not a move of this one |
| Screening is close (ADR-0025) | Revisit the whole profile: multi-AZ database, WAF, Temporal on its own instance or Temporal Cloud |

## Alternatives considered

**Keep ECS on Fargate.** Rejected on cost floor and on LiveKit's networking needs.

**Fargate for stateless services, EC2 for LiveKit.** Solves the media problem but keeps the load
balancer, NAT and per-task costs, and splits operations across two models for one person.

**A London VM (DigitalOcean `lon1`, Vultr, Akamai, UpCloud, OVHcloud UK, Lightsail or EC2 in
`eu-west-2`).** The proposed version's default, because it kept ADR-0001's region unchanged. Not chosen:
the owner chose Hetzner on cost, with the residency change above made deliberately. It remains the
answer if UK residency becomes a requirement.

**A managed PaaS (Fly.io, Render, Railway).** Rejected for the same reasons ADR-0001 gave (weaker
residency and audit evidence) plus UDP media support that varies by platform.

**Single-node Kubernetes (k3s).** Portable, but more moving parts than Compose for one host, with
nothing gained until there are several hosts.

## Consequences

- Positive: the monthly bill drops to roughly one inexpensive VM plus pay-per-use storage and model
  providers.
- Positive: LiveKit runs the way its docs recommend, which retires the largest media risk.
- Positive: the same images and environment move unchanged to a bigger shape later.
- Negative: the host is a single point of failure. A host or site outage is an outage, and maintenance
  needs a short window. This is stated plainly to students.
- Negative: OS patching, disk space, certificates and backups are now the owner's job. Automation and
  alerts reduce this, but do not remove it.
- Negative: candidate data is no longer stored in the UK. Lawful under UK adequacy for the EEA, but it
  changes what any location statement may say, and a UK-only buyer would need a UK peer region.
- Negative: media round trips from UK students to Germany are longer than to London. ADR-0012's latency
  budget is measured from the UK as part of RTC-01's matrix rather than assumed.
- Security: no instance role means long-lived storage keys; they are scoped to the buckets and rotated.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| Disk fills and PostgreSQL stops | Container logs capped, disk alert at 75%, recordings live in the object store, not on disk |
| Backups silently stop | The backup service turns unhealthy when the last base backup is over 26 hours old; WAL archive lag watched; monthly restore rehearsal |
| Students on restrictive networks cannot reach media | TURN over UDP and ICE over TCP now; if RTC-01's matrix shows failures, add a second IPv4 so TURN/TLS can use 443 |
| Media and database contend for CPU | ICT-16's latency metrics and host CPU are watched together; a dedicated-vCPU type, then the second growth step, are the remedies |
| Leaked storage keys | Bucket-scoped policy, rotation, secret scanning in CI already in place |
| Hetzner refuses or limits new servers for a new account | Reported for some accounts in 2026; the London VM alternative takes the same compose file unchanged |

## Reversibility and migration

Cheap in both directions. Moving to a London VM, back to ECS or onto an orchestrator reuses the same
images and environment variables; the work is in the platform's own configuration, not the code. Moving
PostgreSQL to a managed service is a dump-and-restore or a replica cutover. Moving region is a restore
from the object store into the new host, which the monthly rehearsal already practises.

## Validation

- `tools/load-test` shows the host meets ADR-0012's latency budget at the expected student concurrency,
  measured from the UK.
- A restore to a fresh host from object storage succeeds, and its time is recorded.
- RTC-01's browser and network matrix passes against the production host, including a restrictive
  network.
- The monthly bill is recorded for the first three months and compared with this ADR's expectation.

## Implementation outline

1. Write `infrastructure/single-host/` with the compose file, Caddyfile, cloud-init, backup
   configuration and a README runbook.
2. Prove backup and restore on a throwaway VM.
3. Add a deploy job to CI that updates digests over SSH, and a rollback command.
4. Run the load test and the media matrix, then record the provider, size and results.
5. On acceptance, update ADR-0001's table, [deployment-topology.md](../../operations/deployment-topology.md)
   and the README's "Where this runs".

## Implementation notes

Steps 1, 3 and 5 are built; steps 2 and 4 need a real server and are owed. Readings recorded:

- **WAL-G, chosen by a restore.** Rehearsed locally on 2026-12-07 against the production compose file's
  own data tier, with LocalStack standing in for S3: WAL archived continuously, a base backup taken at
  start, and `postgres/restore.sh` restored into an empty volume to a chosen time, returning the row
  written before it and not the one after, with Temporal's database restored alongside. It took four
  seconds on a few megabytes, which says nothing about production; step 2 measures that on a real VM.
  pgBackRest was not tried, because WAL-G passed and is one static binary in the server's own image.
- **The rehearsal found a real failure.** The postgres image's init hook skipped a script that was not
  executable, and the server came up healthy with no `temporal` role, which the hook never retries on an
  existing data directory. `tools/singlehost` now fails on any script in the directory without the
  executable bit.
- **Data loss on a lost host is bounded at a minute** by `archive_timeout=60`: a commit is in the object
  store within a minute even when little is written. The rehearsal showed the other side of it: a
  restore to a time later than the last archived WAL stops rather than guessing, and `restore.sh` now
  says so instead of waiting forever.
- **TURN over TLS on 5349 is not configured yet.** It needs a certificate LiveKit can read, and Caddy
  holds the host's. TURN over UDP and ICE over TCP are configured; the TLS path is added if RTC-01's
  restrictive-network matrix needs it, alongside the second-IPv4 mitigation above.
- **Temporal runs from `temporalio/server` with its schema applied by `temporal-sql-tool`** from the
  admin-tools image as a one-shot on every deploy, not from the `auto-setup` image, which Temporal does
  not support in production. The namespace `prepeet-production` is created with 30 days of history.
- **The worker's hop to the intelligence plane is mutual TLS on one host.** Production configuration
  refuses that hop in plaintext, and `host/pki.sh` makes a private authority once, rather than this
  deployment declaring an exception. Temporal and PostgreSQL connections stay on the compose network in
  plaintext; nothing outside the host can reach either.
- **Images.** CI now builds and, on `main`, pushes seven images to GitHub's container registry: `api`,
  `worker`, `migrate`, `content` (contentctl with the artifacts it publishes, a new target in the
  platform Dockerfile), `postgres` (with WAL-G), `intelligence` and `web` (a new Dockerfile). The release
  file naming them by digest is kept as a CI artifact, and `tools/singlehost check-release` refuses one
  that names a tag or misses an image.
- **Deploy is by hand, from the Actions tab.** The Deploy workflow runs ADR-0026's toolchain gate
  first, fetches the release CI kept for the chosen commit, copies `infrastructure/single-host/` from
  that commit and runs `deploy.sh`, which rolls back by itself if the release does not come up healthy.
  Its secrets (`DEPLOY_HOST`, `DEPLOY_SSH_KEY`, `DEPLOY_KNOWN_HOSTS`) are not configured yet.
- **`PREPEET_S3_REGION`'s default stays `eu-west-2`,** the local stack's region: production sets
  `eu-central-1` in its environment file, and moving the default would break every existing local
  stack's buckets. Test fixtures that insert tenants with `eu-west-2` are labels and were left alone.
- **Alerting is not built.** The backup service's health and the container states are visible in
  `docker compose ps`; sending them anywhere waits on SEC-08's telemetry vendor, as the collector does.
