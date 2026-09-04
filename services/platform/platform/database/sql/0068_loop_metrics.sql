-- 0068: how each interview's loop actually ran.
--
-- ICT-03. The controller in this epic replaces a live loop, and ICT-14's
-- rollout compares the two per boundary. Without a place to hold the numbers,
-- that comparison is "it feels more natural", and the alternative to measuring
-- first is discovering a regression from a candidate's complaint.
--
-- Every column is a count, a duration, an identifier or a boundary. There is
-- no transcript content here and there must never be: these rows leave the
-- tenant boundary in dashboards and alerts, where what somebody said in an
-- interview cannot go. The way that leaks is a column added later by somebody
-- who did not think of it as content, which is why the Go derivation is
-- guarded by a test that reads its whole encoded output.
--
-- Derived at seal from events the session already holds, so the live path
-- writes nothing extra and the measurement cannot be the thing that fails an
-- interview. One row per session, written once.
--
-- Implements part of ICT-03.

CREATE TABLE interview.loop_metrics (
    session_id               uuid        PRIMARY KEY REFERENCES interview.sessions (id) ON DELETE CASCADE,

    -- The owner columns, mirrored from the session, so this table's policies
    -- are the session's policies.
    candidate_id             uuid        NOT NULL REFERENCES identity.users (id),
    tenant_id                uuid        REFERENCES tenancy.tenants (id),

    -- The boundary. A number with no boundary on it cannot answer the
    -- question the rollout exists to ask.
    mode                     text        NOT NULL CHECK (mode IN ('practice', 'screening')),
    shape                    text        NOT NULL DEFAULT '',
    plan_reference           text        NOT NULL DEFAULT '',
    plan_digest              text        NOT NULL DEFAULT '',
    model_version            text        NOT NULL DEFAULT '',
    sealed_by                text        NOT NULL DEFAULT '',

    questions_asked          integer     NOT NULL CHECK (questions_asked >= 0),
    candidate_turns          integer     NOT NULL CHECK (candidate_turns >= 0),
    -- The ratio of these two is what says whether treating one recognition
    -- final as a completed answer was costing candidates questions.
    candidate_final_segments integer     NOT NULL CHECK (candidate_final_segments >= 0),
    -- Questions no model chose. A degraded interview has to be countable as
    -- one, or a provider outage looks like an ordinary day in the aggregate.
    fallback_questions       integer     NOT NULL CHECK (fallback_questions >= 0),
    interruptions            integer     NOT NULL CHECK (interruptions >= 0),

    active_seconds           integer     NOT NULL CHECK (active_seconds >= 0),

    decisions_measured       integer     NOT NULL CHECK (decisions_measured >= 0),
    median_decision_ms       bigint      NOT NULL CHECK (median_decision_ms >= 0),
    -- The slowest rather than a mean: a mean hides the turn that took eight
    -- seconds, which is the one the candidate noticed.
    slowest_decision_ms      bigint      NOT NULL CHECK (slowest_decision_ms >= 0),

    -- The interviewer asked to end and something else sealed the session.
    -- Named rather than inferred from "expired with an interviewer nearby",
    -- which is a guess.
    model_end_did_not_seal   boolean     NOT NULL DEFAULT false,

    measured_at              timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE interview.loop_metrics IS
    'How one interview''s loop ran: counts, durations, identifiers and the '
    'boundary it belongs to. No transcript content, ever. Derived at seal '
    'from events the session already holds.';

-- The rollout's own query: this boundary, over this period.
CREATE INDEX loop_metrics_by_boundary
    ON interview.loop_metrics (mode, shape, plan_digest, measured_at);

ALTER TABLE interview.loop_metrics ENABLE ROW LEVEL SECURITY;
ALTER TABLE interview.loop_metrics FORCE ROW LEVEL SECURITY;

CREATE POLICY loop_metrics_tenant ON interview.loop_metrics
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY loop_metrics_candidate ON interview.loop_metrics
    USING (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- No UPDATE and no DELETE. A measurement of an interview that has been sealed
-- describes something that already happened; one that could be revised later
-- is not a measurement of it.
GRANT SELECT, INSERT ON interview.loop_metrics TO prepeet_app;
