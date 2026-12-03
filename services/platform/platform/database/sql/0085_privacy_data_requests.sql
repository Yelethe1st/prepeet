-- 0085: a person's requests about their own data.
--
-- A candidate asks for a copy of what is held about them, a correction, or
-- deletion, and needs to see where each request stands, who owns it, when it
-- is due, and in plain words what could not be done and why (SEC-07). Until
-- now settings promised these and nothing recorded one.
--
-- Two tables, because a request and its progress have different authors.
-- The request is the person's, written once and never edited: what they
-- asked, and when. Its progress is the privacy team's, an append-only
-- history of states with an explanation and, at the end, evidence the person
-- can keep. The current state is the latest event, and a request with none
-- is received. Keeping the history rather than a state column means "when
-- did this become in progress, and who said so" stays answerable, which is
-- what a regulator asking about a late response will want.
--
-- Fulfilment is manual for now (DEC-35): an operator assembles the export or
-- runs the deletion and records the outcome here through opsctl. SEC-05 and
-- SEC-06 automate the work; the record and the status surface do not change
-- when they do.
--
-- A schema of its own, for ADR-0002's rule of one schema per module: the
-- privacy module owns these tables, and fulfilment will read across every
-- other module through their own ports rather than by naming their tables.
--
-- Implements part of SEC-07.

CREATE SCHEMA IF NOT EXISTS privacy;

GRANT USAGE ON SCHEMA privacy TO prepeet_app, prepeet_readonly;

CREATE TABLE privacy.data_requests (
    -- UUIDv7, so the person's list reads newest first by id.
    id          uuid        PRIMARY KEY,

    -- The person asking, and the only person the request is about. There is
    -- no tenant: a person's data spans their practice and every employer
    -- they screened for, and the request is theirs, not a workspace's.
    user_id     uuid        NOT NULL REFERENCES identity.users (id),

    kind        text        NOT NULL CHECK (kind IN ('export', 'correction', 'deletion')),

    -- What the person wants corrected, in their words. Required for a
    -- correction, because "something is wrong" cannot be acted on, and
    -- refused otherwise, because a free-text box on an export is a place for
    -- data nobody asked to hold.
    detail      text,
    CONSTRAINT data_requests_detail_fits_kind CHECK (
        (kind = 'correction' AND detail IS NOT NULL AND length(btrim(detail)) > 0)
        OR (kind <> 'correction' AND detail IS NULL)
    ),

    received_at timestamptz NOT NULL DEFAULT now(),

    -- When the response is due, fixed at receipt so a policy change later
    -- never moves a deadline somebody was already given. The duration is
    -- DEC-35's provisional one month.
    due_at      timestamptz NOT NULL,
    CONSTRAINT data_requests_due_after_receipt CHECK (due_at > received_at)
);

COMMENT ON TABLE privacy.data_requests IS
    'A person''s request about their own data: export, correction or deletion. '
    'Written once by the person and never edited; progress is in '
    'privacy.data_request_events.';

CREATE INDEX data_requests_user_idx ON privacy.data_requests (user_id, id DESC);
-- The privacy team's queue reads by deadline.
CREATE INDEX data_requests_due_idx ON privacy.data_requests (due_at);

CREATE TABLE privacy.data_request_events (
    id          uuid        PRIMARY KEY,
    request_id  uuid        NOT NULL REFERENCES privacy.data_requests (id),

    state       text        NOT NULL
                CHECK (state IN ('in_progress', 'completed', 'partly_completed', 'refused')),

    -- What the person is told, in plain language. Required: SEC-07 says an
    -- exception (a legal hold, a hiring record an employer must keep) is
    -- explained, and a state with no words is not an explanation.
    note        text        NOT NULL CHECK (length(btrim(note)) > 0),

    -- What the person can keep once it is done: a reference to the delivered
    -- export, or the deletion report. Required for the end states and
    -- refused on the way there, so "completed" cannot be recorded without it.
    evidence    text,
    CONSTRAINT data_request_events_evidence_at_the_end CHECK (
        (state IN ('completed', 'partly_completed') AND evidence IS NOT NULL
            AND length(btrim(evidence)) > 0)
        OR (state IN ('in_progress', 'refused') AND evidence IS NULL)
    ),

    -- The named operator who recorded it.
    recorded_by uuid        NOT NULL REFERENCES identity.users (id),
    recorded_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE privacy.data_request_events IS
    'The privacy team''s progress on a data request, append-only. The latest '
    'event is the request''s state; none means received.';

CREATE INDEX data_request_events_request_idx ON privacy.data_request_events (request_id, recorded_at);

-- Append-only, both of them. A request restated, or progress rewritten, is
-- a record of a promise that no longer says what was promised.
CREATE FUNCTION privacy.refuse_rewrite() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'privacy records are append-only: % on % refused', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END;
$$;

CREATE TRIGGER data_requests_append_only
    BEFORE UPDATE OR DELETE ON privacy.data_requests
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_rewrite();

CREATE TRIGGER data_request_events_append_only
    BEFORE UPDATE OR DELETE ON privacy.data_request_events
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_rewrite();

ALTER TABLE privacy.data_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE privacy.data_requests FORCE ROW LEVEL SECURITY;
ALTER TABLE privacy.data_request_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE privacy.data_request_events FORCE ROW LEVEL SECURITY;

-- The person, acting as themselves and under no tenant: they file and read
-- their own requests. A tenant-scoped transaction reaches nothing here,
-- because no employer has any business with a person's data requests.
CREATE POLICY data_requests_owner ON privacy.data_requests
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- A named operator reads the queue across people, select only: they work
-- requests, they do not file them for anybody.
CREATE POLICY data_requests_operator ON privacy.data_requests
    FOR SELECT
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL);

-- The person reads the progress on their own requests, through the request
-- they own, and writes none of it.
CREATE POLICY data_request_events_owner ON privacy.data_request_events
    FOR SELECT
    USING (EXISTS (
        SELECT 1 FROM privacy.data_requests r
        WHERE r.id = request_id
          AND r.user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
          AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL));

-- A named operator records progress, and reads it.
CREATE POLICY data_request_events_operator ON privacy.data_request_events
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL
                AND recorded_by = NULLIF(current_setting('app.operator_id', true), '')::uuid);

GRANT SELECT, INSERT ON privacy.data_requests TO prepeet_app;
GRANT SELECT, INSERT ON privacy.data_request_events TO prepeet_app;
GRANT SELECT ON privacy.data_requests, privacy.data_request_events TO prepeet_readonly;
