# infrastructure: environments

## What this owns

The local development stack (`local/`) and production (`single-host/`): one Hetzner server in Germany
running a compose file, per [ADR-0024](../docs/architecture/decisions/0024-one-host-in-germany-until-a-trigger-says-otherwise.md).
Its runbook is [single-host/README.md](single-host/README.md). The cloud resources around it (the server,
its firewall, the S3 buckets and IAM users) are created by hand from that runbook today; describing them
in OpenTofu is the next step towards the rule below.

## What this must never do

Nothing here is applied by hand. Environments are reproducible from these definitions.
