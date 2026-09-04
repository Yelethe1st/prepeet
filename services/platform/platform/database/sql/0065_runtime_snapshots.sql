-- 0065: runtime snapshots, an acceleration and never a second source of truth.
--
-- ICT-06. The controller's state is a deterministic fold over the accepted
-- control events, and a fold from zero is always available and always correct.
-- This table exists so a worker resuming a long interview does not have to
-- replay every event to find out where it is, and for no other reason.
--
-- Two properties follow from that, and both are enforced here rather than
-- trusted to the caller.
--
-- The digest is stored. It is what the state hashed to when the fold produced
-- it, so a row edited by anything else disagrees with it and is discarded and
-- rebuilt. A digest recomputed at read time from the row being checked would
-- agree with itself whatever the row said, which is not a check.
--
-- One row per session, replaced in place. Snapshot history would be a second
-- record of the interview, and a second record is a second thing to disagree
-- with the events; if a snapshot is ever wrong, the answer is the event stream,
-- not an older snapshot.
--
-- Implements part of ICT-06.

CREATE TABLE interview.runtime_snapshot (
    session_id      uuid        PRIMARY KEY REFERENCES interview.sessions (id) ON DELETE CASCADE,

    -- The owner columns, mirrored from the session so this table's policies can
    -- be the session's policies, exactly as interruption does it.
    candidate_id    uuid        NOT NULL REFERENCES identity.users (id),
    tenant_id       uuid        REFERENCES tenancy.tenants (id),

    -- Which fold wrote this. A snapshot written by one version is not read by
    -- another: the fold's shape is what the digest covers, so a version change
    -- makes every existing digest meaningless rather than merely stale.
    schema_version  text        NOT NULL,

    -- The bundle the state was folded against. The same events against
    -- different pins are a different interview, so a snapshot is only valid
    -- for the bundle that produced it.
    bundle_digest   text        NOT NULL,

    -- How far the fold had reached. A resume folds only what comes after.
    folded_cursor   integer     NOT NULL CHECK (folded_cursor >= 0),

    state           jsonb       NOT NULL,
    state_digest    text        NOT NULL,

    written_at      timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE interview.runtime_snapshot IS
    'The controller''s folded state, cached so a resume need not replay every '
    'event. One row per session, replaced in place, verified by digest and '
    'discarded when it disagrees. The accepted control events remain the '
    'source of truth.';

ALTER TABLE interview.runtime_snapshot ENABLE ROW LEVEL SECURITY;
ALTER TABLE interview.runtime_snapshot FORCE ROW LEVEL SECURITY;

CREATE POLICY runtime_snapshot_tenant ON interview.runtime_snapshot
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY runtime_snapshot_candidate ON interview.runtime_snapshot
    USING (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- No DELETE: a snapshot is superseded by the next write, and a session's
-- removal cascades. Nothing else has a reason to remove one.
GRANT SELECT, INSERT, UPDATE ON interview.runtime_snapshot TO prepeet_app;
