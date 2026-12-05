# ADR-0024: Production runs as one container set on one host in London, until a trigger says otherwise

**Status:** Proposed  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** The Compute, Database, Secrets and Edge rows of [ADR-0001](0001-hosting-platform-and-regional-topology.md)'s service table, on acceptance  
**Superseded by:** None

Amends [ADR-0007](0007-durable-execution-with-self-hosted-temporal.md) (where Temporal's database runs)
and [ADR-0012](0012-livekit-carries-live-voice.md) (where LiveKit runs). Keeps ADR-0001's region,
residency commitment and point-in-time recovery.

## Context

ADR-0001 chose ECS on Fargate, multi-AZ RDS, Secrets Manager with KMS, and CloudFront with WAF. That is
a sound shape for a staffed team selling screening to employers. It is the wrong shape for where the
product is now:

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

Production is **one Linux VM in a UK (London) region, running the container set with Docker Compose.**
The compose file in `infrastructure/single-host/` is the deployment description.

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

**Starting size: 4 vCPU, 8 GB RAM, about 160 GB SSD.** This is an estimate, not a measurement. It is
confirmed or corrected with `tools/load-test` before students are invited.

### Provider

The provider is configuration, chosen at purchase against these criteria and recorded in the
operations runbook:

- **Hard:** a London or other UK region (keeps ADR-0001's residency promise unchanged); a KVM VM with
  root access; a public IPv4 address; inbound UDP allowed; a firewall (provider-level or `nftables`);
  disk snapshots or backups; a data processing agreement.
- **Soft:** an API or OpenTofu/Terraform provider, so the host can be rebuilt from code.

Candidates with London regions include DigitalOcean (`lon1`), Vultr, Akamai/Linode, UpCloud, OVHcloud
UK, AWS Lightsail or EC2 in `eu-west-2`, and budget hosts. Indicative prices from third-party listings,
**unverified and to be checked at purchase:** about $48 a month for a 4 vCPU / 8 GB shared-CPU Droplet,
and about €12 a month for a 4 vCPU / 8 GB budget VPS (Clouvider VPS.8, aggregator data from October
2026).

### Object storage

The S3 API stays the contract. **Default: S3 in `eu-west-2`**, because the adapter and its integration
suite were proven against real S3 semantics (ADR-0001), versioning is available, and at practice volumes
the cost is pay-per-gigabyte (about $0.024 per GB-month per a 2026 price index, to be checked). Access
uses an IAM user whose policy is limited to the production buckets, with keys rotated on a schedule,
because a VM outside AWS has no instance role.

Any other UK S3-compatible store may replace it if it passes `services/platform/platform/objectstore`'s
integration suite, including `ListMultipartUploads`, which is why ADR-0001 rejected MinIO.

### Database and recovery

PostgreSQL runs in a container with WAL archiving and base backups to the object store, so ADR-0001's
point-in-time recovery holds. The tool (WAL-G or pgBackRest) is chosen in the implementing work by
running a restore, not by preference. A restore is rehearsed before the first student session and
monthly after that, and the measured recovery time is written into
[disaster-recovery.md](../../operations/disaster-recovery.md).

### Secrets

ADR-0001's Secrets Manager with KMS is replaced by one root-owned environment file per service on the
host, rendered from a SOPS file encrypted with `age` and kept outside this repository. No secret is
baked into an image. The provider's disk encryption is used where it is offered.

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
| Screening is close (ADR-0025) | Revisit the whole profile: multi-AZ database, WAF, Temporal on its own instance or Temporal Cloud London |

## Alternatives considered

**Keep ECS on Fargate.** Rejected on cost floor and on LiveKit's networking needs.

**Fargate for stateless services, EC2 for LiveKit.** Solves the media problem but keeps the load
balancer, NAT and per-task costs, and splits operations across two models for one person.

**A managed PaaS (Fly.io, Render, Railway).** Rejected for the same reasons ADR-0001 gave (weaker
residency and audit evidence) plus UDP media support that varies by platform.

**Single-node Kubernetes (k3s).** Portable, but more moving parts than Compose for one host, with
nothing gained until there are several hosts.

**Hetzner in Germany.** Likely the cheapest capable option, but it has no UK location, so choosing it
means amending ADR-0001's residency commitment and the candidate disclosure that states it. It stays
available as a deliberate choice, not a quiet one.

## Consequences

- Positive: the monthly bill drops to roughly one VM plus pay-per-use storage and model providers.
- Positive: LiveKit runs the way its docs recommend, which retires the largest media risk.
- Positive: the same images and environment move unchanged to a bigger shape later.
- Negative: the host is a single point of failure. A host or zone outage is an outage, and maintenance
  needs a short window. This is stated plainly to students.
- Negative: OS patching, disk space, certificates and backups are now the owner's job. Automation and
  alerts reduce this, but do not remove it.
- Security: no instance role means long-lived storage keys; they are scoped to the buckets and rotated.
  Restricted content stays in the UK at rest.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| Disk fills and PostgreSQL stops | Disk alert at 75%, log rotation, recordings live in the object store, not on disk |
| Backups silently stop | Alert on WAL archive lag and missing nightly base backup; monthly restore rehearsal |
| Students on restrictive networks cannot reach media | TURN on TCP/TLS; if RTC-01's matrix shows failures, add a second IPv4 so TURN/TLS can use 443 |
| Media and database contend for CPU | ICT-16's latency metrics and host CPU are watched together; the second growth step is the remedy |
| Leaked storage keys | Bucket-scoped policy, rotation, secret scanning in CI already in place |

## Reversibility and migration

Cheap in both directions. Moving back to ECS or onto an orchestrator reuses the same images and
environment variables; the work is in the platform's own configuration, not the code. Moving PostgreSQL
to a managed service is a dump-and-restore or a replica cutover.

## Validation

- `tools/load-test` shows the host meets ADR-0012's latency budget at the expected student concurrency.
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
