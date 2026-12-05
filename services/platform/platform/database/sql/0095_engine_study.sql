-- 0095: who is in the engine comparison, and which arm each session ran on.
--
-- ICT-21 compares the composed voice loop with a native speech-to-speech
-- engine. DEC-41 (provisional) decides who may take part and what their
-- sessions count for: only people who consented in writing, recorded by a
-- named operator, and none of their study sessions reach skills,
-- progression, goals or readiness, on either arm.
--
-- Two records, both the candidate's own and both append-only.
--
-- engine_study_enrolments: each enrolment or withdrawal is a row; the latest
-- is the person's standing. The first arm is recorded at enrolment because
-- the comparison alternates arms per person from it, so that order effects
-- fall on both arms alike.
--
-- engine_study_arms: one row per session in the study, written the first
-- time the agent reads that session's brief and never again. Its presence is
-- what keeps the session out of progression, whichever arm it ran on, so a
-- withdrawal does not turn an earlier study session into evidence.
--
-- No foreign key to the session, for the reason 0092 gives: the record of
-- what a person agreed to, and which arm they were put on, is evidence that
-- outlives the session it governed. Neither table holds anything they said.

CREATE TABLE candidate.engine_study_enrolments (
    id          uuid        PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES identity.users (id),
    decision    text        NOT NULL CHECK (decision IN ('enrolled', 'withdrawn')),
    -- Set on enrolment and only then.
    first_arm   text        CHECK (first_arm IN ('composed', 'native')),
    -- For an enrolment, where the written consent is kept; for a withdrawal,
    -- how the person asked to stop. Never empty: a decision nobody can trace
    -- is one that must not be acted on.
    reference   text        NOT NULL CHECK (length(btrim(reference)) > 0),
    operator_id uuid        NOT NULL REFERENCES identity.users (id),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((decision = 'enrolled') = (first_arm IS NOT NULL))
);

CREATE INDEX engine_study_enrolments_by_user
    ON candidate.engine_study_enrolments (user_id, recorded_at DESC);

COMMENT ON TABLE candidate.engine_study_enrolments IS
    'Each enrolment in or withdrawal from the ICT-21 engine comparison, with '
    'where the written consent is kept and who recorded it. Append-only; the '
    'latest row is the standing. DEC-41.';

CREATE TABLE candidate.engine_study_arms (
    session_id  uuid        PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES identity.users (id),
    arm         text        NOT NULL CHECK (arm IN ('composed', 'native')),
    assigned_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX engine_study_arms_by_user ON candidate.engine_study_arms (user_id);

COMMENT ON TABLE candidate.engine_study_arms IS
    'The arm each study session ran on, assigned once at the first brief read. '
    'A session listed here is kept out of progression whatever its arm. ICT-21, DEC-41.';

ALTER TABLE candidate.engine_study_enrolments ENABLE ROW LEVEL SECURITY;
ALTER TABLE candidate.engine_study_enrolments FORCE ROW LEVEL SECURITY;
ALTER TABLE candidate.engine_study_arms ENABLE ROW LEVEL SECURITY;
ALTER TABLE candidate.engine_study_arms FORCE ROW LEVEL SECURITY;

CREATE POLICY engine_study_enrolments_owner ON candidate.engine_study_enrolments
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

CREATE POLICY engine_study_arms_owner ON candidate.engine_study_arms
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- Under an employer's tenant context neither table is reachable, in either
-- direction: a candidate's practice is never employer business.
CREATE TRIGGER engine_study_enrolments_no_tenant_context
    BEFORE INSERT OR UPDATE OR DELETE ON candidate.engine_study_enrolments
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_tenant_context();

CREATE TRIGGER engine_study_arms_no_tenant_context
    BEFORE INSERT OR UPDATE OR DELETE ON candidate.engine_study_arms
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_tenant_context();

CREATE FUNCTION candidate.refuse_study_rewrite()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION
        'the engine study record is append-only: a change of mind is a new row, '
        'and a session keeps the arm it was given';
END $$;

CREATE TRIGGER engine_study_enrolments_append_only
    BEFORE UPDATE OR DELETE ON candidate.engine_study_enrolments
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_study_rewrite();

CREATE TRIGGER engine_study_arms_append_only
    BEFORE UPDATE OR DELETE ON candidate.engine_study_arms
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_study_rewrite();

GRANT SELECT, INSERT ON candidate.engine_study_enrolments TO prepeet_app;
GRANT SELECT, INSERT ON candidate.engine_study_arms TO prepeet_app;
-- 0001's default privileges grant UPDATE and DELETE on every module table;
-- an append-only record takes them back rather than relying on the trigger
-- alone.
REVOKE UPDATE, DELETE ON candidate.engine_study_enrolments FROM prepeet_app;
REVOKE UPDATE, DELETE ON candidate.engine_study_arms FROM prepeet_app;
