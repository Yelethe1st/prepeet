-- 0066: the record of what the interviewer was authorized to say, written
-- before the words exist.
--
-- ICT-08. This is the single rule that removes most of the restart and
-- duplicate-speech ambiguity from the live loop: the directive commits, and
-- only then does synthesis begin. A worker that dies between the two leaves a
-- row saying exactly what was owed, so the next worker says it once. Without
-- the row, a death after synthesis started and before it finished is
-- indistinguishable from a death before it started, and the only choices are
-- to risk asking twice or risk never asking.
--
-- The proposal id is the primary key rather than a fresh one, so a redelivered
-- proposal - a retried activity, a duplicated message - lands on the row it
-- already wrote instead of creating a second directive for the same decision.
--
-- Speech is recorded as it happens rather than inferred from timing. "It has
-- been eight seconds so it must have finished" is a guess, and ICT-11 makes it
-- a wrong one: a candidate can interrupt, and what the interviewer actually
-- said is then shorter than what it was authorized to say. spoken_text is that
-- difference, and it is what the transcript must carry.
--
-- Implements part of ICT-08.

CREATE TABLE interview.directive (
    -- The proposal's own id. One decision, one row, however many times the
    -- proposal is delivered.
    id                uuid        PRIMARY KEY,
    session_id        uuid        NOT NULL REFERENCES interview.sessions (id) ON DELETE CASCADE,

    -- The owner columns, mirrored from the session, so this table's policies
    -- are the session's policies.
    candidate_id      uuid        NOT NULL REFERENCES identity.users (id),
    tenant_id         uuid        REFERENCES tenancy.tenants (id),

    -- Where in the timeline this was decided, so a directive can be placed
    -- against the events that produced it.
    connection_epoch  integer     NOT NULL CHECK (connection_epoch >= 0),
    based_on_cursor   integer     NOT NULL CHECK (based_on_cursor >= 0),

    action            text        NOT NULL,
    stage_id          text        NOT NULL,
    topic_id          text        NOT NULL DEFAULT '',
    -- What the interviewer was authorized to say. Never edited: a change is a
    -- new directive, because the authorization is the thing being recorded.
    content           text        NOT NULL,
    reason_code       text        NOT NULL,

    -- Which route and model decided this, so a question is attributable.
    route             text        NOT NULL DEFAULT '',
    model             text        NOT NULL DEFAULT '',
    model_revision    text        NOT NULL DEFAULT '',
    prompt_version    text        NOT NULL DEFAULT '',
    policy_version    text        NOT NULL DEFAULT '',

    -- The lifecycle, as facts rather than inferences.
    --
    -- accepted     committed, not yet spoken. What a resuming worker owes.
    -- speaking     synthesis began. A second worker leaves it alone.
    -- spoken       said in full.
    -- interrupted  cut short; spoken_text is what was actually heard.
    -- superseded   never spoken, because the world moved first.
    status            text        NOT NULL DEFAULT 'accepted'
                                  CHECK (status IN ('accepted', 'speaking', 'spoken',
                                                    'interrupted', 'superseded')),

    -- What was actually heard, which is what the transcript must carry. Empty
    -- until speech completes, and shorter than content after an interruption.
    spoken_text       text        NOT NULL DEFAULT '',

    accepted_at       timestamptz NOT NULL DEFAULT now(),
    speech_started_at timestamptz,
    speech_ended_at   timestamptz,

    -- A directive cannot have finished before it started, and cannot have
    -- started before it was accepted. Stated here because the ordering is the
    -- claim the table exists to make.
    CONSTRAINT directive_speech_ordered CHECK (
        (speech_started_at IS NULL OR speech_started_at >= accepted_at)
        AND (speech_ended_at IS NULL OR speech_started_at IS NOT NULL)
        AND (speech_ended_at IS NULL OR speech_ended_at >= speech_started_at)),

    -- A directive that was spoken has its ending recorded, and one that has
    -- not finished speaking does not claim to have one.
    CONSTRAINT directive_terminal_has_an_ending CHECK (
        (status IN ('spoken', 'interrupted')) = (speech_ended_at IS NOT NULL)),

    -- A superseded directive was never spoken, so it carries no speech times
    -- at all. Stamping one would put a moment of speech in the record for
    -- words that never left the machine.
    CONSTRAINT directive_superseded_was_never_spoken CHECK (
        status <> 'superseded'
        OR (speech_started_at IS NULL AND speech_ended_at IS NULL))
);

COMMENT ON TABLE interview.directive IS
    'What the interviewer was authorized to say, committed before synthesis '
    'begins so a worker death cannot mean asking twice or never. Speech start, '
    'completion and interruption are recorded rather than inferred, and '
    'spoken_text is what the candidate actually heard.';

CREATE INDEX directive_by_session ON interview.directive (session_id, accepted_at);

-- The one a resuming worker looks for: a session has at most one directive
-- owed or in flight at a time, and two would mean two questions racing into
-- one candidate's ears.
CREATE UNIQUE INDEX directive_one_in_flight ON interview.directive (session_id)
    WHERE status IN ('accepted', 'speaking');

ALTER TABLE interview.directive ENABLE ROW LEVEL SECURITY;
ALTER TABLE interview.directive FORCE ROW LEVEL SECURITY;

CREATE POLICY directive_tenant ON interview.directive
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY directive_candidate ON interview.directive
    USING (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- What a directive authorized is a record of a decision, so the authorization
-- itself never changes: the trigger below permits only the lifecycle columns
-- to move, and only forwards.
CREATE OR REPLACE FUNCTION interview.refuse_directive_rewrite() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.session_id, NEW.candidate_id, NEW.connection_epoch, NEW.based_on_cursor,
        NEW.action, NEW.stage_id, NEW.topic_id, NEW.content, NEW.reason_code,
        NEW.accepted_at)
       IS DISTINCT FROM
       (OLD.session_id, OLD.candidate_id, OLD.connection_epoch, OLD.based_on_cursor,
        OLD.action, OLD.stage_id, OLD.topic_id, OLD.content, OLD.reason_code,
        OLD.accepted_at) THEN
        RAISE EXCEPTION 'a directive records what was authorized; a change is a new directive'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF OLD.status IN ('spoken', 'interrupted', 'superseded') THEN
        RAISE EXCEPTION 'directive % is already %, and a finished directive does not change',
            OLD.id, OLD.status
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER directive_is_a_record
    BEFORE UPDATE ON interview.directive
    FOR EACH ROW EXECUTE FUNCTION interview.refuse_directive_rewrite();

GRANT SELECT, INSERT, UPDATE ON interview.directive TO prepeet_app;
