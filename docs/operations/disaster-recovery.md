# Disaster Recovery

**Status:** Proposed baseline  
**Owner:** Platform/SRE and security  
**Last updated:** 2026-08-23

## Objectives

Proposed starting database RPO: 15 minutes or better. Proposed service RTO: 4 hours. Business and enterprise commitments must ratify these values.

[ADR-0001](../architecture/decisions/0001-hosting-platform-and-regional-topology.md) runs a single region with point-in-time recovery, so a regional outage is an outage rather than a failover: RTO for region loss is measured in hours and must be stated to tenants rather than implied away. These values stay proposals until a restore has been performed and timed, per the validation in that ADR. Warm standby in a second region is the pre-agreed next step if a buyer will not accept the measured figure.

## On the single host (ADR-0024)

Production is one Hetzner host in Germany ([ADR-0024](../architecture/decisions/0024-one-host-in-germany-until-a-trigger-says-otherwise.md)), so a host loss is a region loss, and recovery is a restore onto a new host:

- **Recovery point.** WAL-G archives WAL continuously to S3 `eu-central-1`, and `archive_timeout=60` puts every commit in the object store within a minute even when little is written. Data loss on a lost host is bounded at about a minute, inside the proposed 15.
- **One server, one point.** Product state and Temporal's state now share a PostgreSQL server, so a point-in-time restore brings both back to the same moment. The idempotency requirement below still stands for the case it was written for (a restore of one without the other), which on this host only happens if somebody restores a single database deliberately.
- **Procedure.** `infrastructure/single-host/postgres/restore.sh`, run against an empty data directory; the runbook is [infrastructure/single-host/README.md](../../infrastructure/single-host/README.md).
- **Measured.** A local rehearsal on 2026-12-07, against the production compose file with LocalStack as S3, restored to a chosen time correctly (the row before the target present, the one after absent, Temporal's database restored with it) in four seconds on a few megabytes. That proves the procedure, not the recovery time. **The recovery time objective stays a proposal until the same restore is timed on a real server**, and that rehearsal repeats monthly with its time recorded here.

| Date | Where | Data size | Restore time | Result |
|---|---|---|---|---|
| 2026-12-07 | Local, LocalStack as S3 | A few MB | 4 s | Correct to the target time |

## Recovery assets

- Managed multi-zone PostgreSQL with PITR.
- Object versioning/replication consistent with residency.
- Temporal persistence backed up with point-in-time recovery, on its own database instance. Settled by [ADR-0007](../architecture/decisions/0007-durable-execution-with-self-hosted-temporal.md): self-hosting means this is our recovery model rather than a vendor's guarantee. Product state and workflow state restore to different points, so workflows must be idempotent against product state rather than assuming it, and the replay drill below has to cover that case rather than only a clean restore.
- Infrastructure/config/contracts/artifacts recoverable from version control and registries.
- Secret/KMS emergency rotation and recovery.
- Provider configuration and webhook destinations backed up without exposing secrets.

## Scenarios

Database corruption/unavailability, region loss, object loss, Temporal outage/history loss, bad migration/deploy, bad artifact/model publication, key compromise, provider outage, webhook backlog, and evaluation-integrity incident.

## Recovery sequence

1. Declare incident and freeze unsafe writes/publications.
2. Establish recovery point and data-residency constraints.
3. Restore infrastructure/state into isolated validation environment.
4. Validate schemas, tenant isolation, session/evaluation references, bundle/artifact digests, object manifests, outbox cursors, workflow idempotency, and audit continuity.
5. Reconcile duplicate/missing deliveries and incomplete workflows.
6. Resume progressively and monitor journey SLOs.
7. Communicate and complete post-incident evidence.

## Exercises

- Quarterly PostgreSQL restore.
- Periodic full journey restore/recovery.
- Worker/Temporal replay and duplicate-delivery drill.
- Key rotation/compromise drill.
- Provider outage/fallback or degraded-mode drill.
- Bad artifact publication freeze/rollback and impacted-session query.

## Runbooks required

Database failover/restore, region outage, stuck/replayed workflow, interrupted session, partial media, provider outage, key rotation, leaked token/media, bad artifact/model, deletion failure, cross-tenant incident, and evaluation-integrity re-review.

## Open decisions

Final RPO/RTO, regional topology, object replication, backup retention/encryption, enterprise communication, and provider exit/fallback.

Temporal recovery model settled by [ADR-0007](../architecture/decisions/0007-durable-execution-with-self-hosted-temporal.md).

