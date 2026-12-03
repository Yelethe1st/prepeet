-- 0088: erasing a person's practice data, as a reviewed, frozen,
-- reconciled workflow (SEC-06, DEC-38).
--
-- What a whole-person deletion may touch is DEC-15's to decide and it has
-- not decided. The part nobody disputes is the person's own practice: no
-- employer holds it, no decision rests on it, and nothing obliges us to
-- keep it. So that is what this erases, and everything else is kept and
-- said to be kept: screening interviews, which are an employer's hiring
-- record; consent and acceptance records, which SEC-04 says survive as
-- evidence; the audit trail, identifiers only; and the account itself,
-- which those records point at.
--
-- The workflow, each step recorded so a rerun resumes rather than repeats:
--   plan       an operator reads what would be erased and what kept, and
--              the plan is stored with the request;
--   freeze     nothing new is recorded for the person until it finishes,
--              enforced here by trigger rather than by every writer
--              remembering to ask;
--   erase      every practice session through 0087's function, then what is
--              not tied to a session: goals, requirements, personalisation,
--              readiness, profile, extracted facts, documents (marked
--              deleted, as 0017 requires of a document row), and the bodies
--              of any data exports;
--   objects    everything under the person's storage prefix, listed empty;
--   reconcile  the scope measured again, and every erasable count zero;
--   complete   the person told what was erased and what was kept and why,
--              and the freeze lifted.
--
-- Implements part of SEC-06.

-- ───────────────────────────────────────────────────────────── the records

CREATE TABLE privacy.deletions (
    request_id  uuid        PRIMARY KEY REFERENCES privacy.data_requests (id),
    user_id     uuid        NOT NULL REFERENCES identity.users (id),

    -- What the operator reviewed before anything was erased.
    plan        jsonb       NOT NULL,
    planned_by  uuid        NOT NULL REFERENCES identity.users (id),
    planned_at  timestamptz NOT NULL DEFAULT now(),

    -- What was erased and kept, once it was.
    report      jsonb,
    completed_at timestamptz,
    CONSTRAINT deletions_complete_with_report CHECK ((completed_at IS NULL) = (report IS NULL))
);

COMMENT ON TABLE privacy.deletions IS
    'A deletion request''s reviewed plan and, once done, its report.';

CREATE TABLE privacy.deletion_steps (
    request_id  uuid        NOT NULL REFERENCES privacy.deletions (request_id),
    step        text        NOT NULL CHECK (step IN ('freeze', 'erase', 'objects', 'reconcile')),
    detail      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    recorded_by uuid        NOT NULL REFERENCES identity.users (id),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (request_id, step)
);

COMMENT ON TABLE privacy.deletion_steps IS
    'Each step of a deletion that has finished, so a rerun resumes where the '
    'last one stopped and repeats nothing.';

-- A person whose practice data is being erased. While a row is here,
-- nothing new is recorded for them (the triggers below).
CREATE TABLE privacy.freezes (
    user_id     uuid        PRIMARY KEY REFERENCES identity.users (id),
    request_id  uuid        NOT NULL REFERENCES privacy.deletions (request_id),
    frozen_at   timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE privacy.freezes IS
    'People whose practice data is being erased. Practice writes for them '
    'are refused until the row is removed.';

-- The plan and the report are records of what was promised and done.
CREATE FUNCTION privacy.deletions_settle_once() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR NEW.request_id <> OLD.request_id OR NEW.user_id <> OLD.user_id
       OR NEW.plan <> OLD.plan OR NEW.planned_by <> OLD.planned_by OR NEW.planned_at <> OLD.planned_at
       OR OLD.completed_at IS NOT NULL THEN
        RAISE EXCEPTION 'a deletion''s plan is fixed and its report written once'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER deletions_settle_once
    BEFORE UPDATE OR DELETE ON privacy.deletions
    FOR EACH ROW EXECUTE FUNCTION privacy.deletions_settle_once();

CREATE TRIGGER deletion_steps_append_only
    BEFORE UPDATE OR DELETE ON privacy.deletion_steps
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_rewrite();

ALTER TABLE privacy.deletions ENABLE ROW LEVEL SECURITY;
ALTER TABLE privacy.deletions FORCE ROW LEVEL SECURITY;
ALTER TABLE privacy.deletion_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE privacy.deletion_steps FORCE ROW LEVEL SECURITY;
ALTER TABLE privacy.freezes ENABLE ROW LEVEL SECURITY;
ALTER TABLE privacy.freezes FORCE ROW LEVEL SECURITY;

-- The privacy team works deletions; the person reads their own.
CREATE POLICY deletions_operator ON privacy.deletions
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL
                AND planned_by = NULLIF(current_setting('app.operator_id', true), '')::uuid);
CREATE POLICY deletions_owner ON privacy.deletions
    FOR SELECT
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

CREATE POLICY deletion_steps_operator ON privacy.deletion_steps
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL
                AND recorded_by = NULLIF(current_setting('app.operator_id', true), '')::uuid);

-- A freeze is set and lifted by an operator, and read by the person's own
-- writes, which is the scope every practice write already runs in: the
-- practice tables admit a row only under the candidate's own app.user_id.
CREATE POLICY freezes_operator ON privacy.freezes
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL);
CREATE POLICY freezes_person ON privacy.freezes
    FOR SELECT
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE ON privacy.deletions TO prepeet_app;
GRANT SELECT, INSERT ON privacy.deletion_steps TO prepeet_app;
GRANT SELECT, INSERT, DELETE ON privacy.freezes TO prepeet_app;
GRANT SELECT ON privacy.deletions, privacy.deletion_steps, privacy.freezes TO prepeet_readonly;

-- ───────────────────────────────────────────────────────────── the freeze

-- Refuses a new practice row for a person being erased. The person column
-- is named per table by the trigger's argument. A screening row passes:
-- an employer's interview is not the person's practice, and stopping it
-- would stop somebody else's hiring.
CREATE FUNCTION privacy.refuse_while_frozen() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row    jsonb := to_jsonb(NEW);
    v_person uuid  := NULLIF(v_row ->> TG_ARGV[0], '')::uuid;
BEGIN
    IF v_row ? 'mode' AND v_row ->> 'mode' <> 'practice' THEN
        RETURN NEW;
    END IF;
    IF NOT (v_row ? 'mode') AND v_row ? 'tenant_id' AND v_row ->> 'tenant_id' IS NOT NULL THEN
        RETURN NEW;
    END IF;
    IF EXISTS (SELECT 1 FROM privacy.freezes f WHERE f.user_id = v_person) THEN
        RAISE EXCEPTION 'PERSON_FROZEN: practice data for this person is being erased; nothing new is recorded until it finishes'
            USING ERRCODE = 'object_in_use';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER sessions_refuse_while_frozen BEFORE INSERT ON interview.sessions
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER control_events_refuse_while_frozen BEFORE INSERT ON interview.control_events
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER results_refuse_while_frozen BEFORE INSERT ON evaluation.results
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER evidence_spans_refuse_while_frozen BEFORE INSERT ON evaluation.evidence_spans
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER articulation_refuse_while_frozen BEFORE INSERT ON evaluation.articulation
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER observations_refuse_while_frozen BEFORE INSERT ON progression.observations
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER goals_refuse_while_frozen BEFORE INSERT ON progression.goals
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER goal_milestones_refuse_while_frozen BEFORE INSERT ON progression.goal_milestones
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER personal_requirements_refuse_while_frozen BEFORE INSERT ON progression.personal_requirements
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER requirement_outcomes_refuse_while_frozen BEFORE INSERT ON progression.requirement_outcomes
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER self_reports_refuse_while_frozen BEFORE INSERT ON progression.confidence_self_reports
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER readiness_refuse_while_frozen BEFORE INSERT ON progression.readiness_snapshots
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('candidate_id');
CREATE TRIGGER profiles_refuse_while_frozen BEFORE INSERT OR UPDATE ON candidate.profiles
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('user_id');
CREATE TRIGGER documents_refuse_while_frozen BEFORE INSERT ON candidate.documents
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('user_id');
CREATE TRIGGER facts_refuse_while_frozen BEFORE INSERT ON candidate.extracted_facts
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('user_id');
CREATE TRIGGER exports_refuse_while_frozen BEFORE INSERT ON privacy.exports
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('user_id');

-- ───────────────────────────────────────────────────────────── the scope

-- What a person's practice erasure would remove, and what it keeps. Read as
-- the person, because the erasable part is exactly what they can reach of
-- their own practice; what is kept is counted where their own scope sees
-- it. kind is 'erase' or 'keep'.
CREATE FUNCTION privacy.erasure_scope(p_person uuid)
RETURNS TABLE (area text, kind text, amount bigint)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NULLIF(current_setting('app.operator_id', true), '') IS NULL THEN
        RAISE EXCEPTION 'the scope of an erasure is read by a named operator'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    PERFORM set_config('app.user_id', p_person::text, true);
    PERFORM set_config('app.tenant_id', '', true);

    RETURN QUERY SELECT 'practice sessions', 'erase', count(*) FROM interview.sessions
        WHERE candidate_id = p_person AND mode = 'practice';
    RETURN QUERY SELECT 'practice sessions still running', 'erase', count(*) FROM interview.sessions
        WHERE candidate_id = p_person AND mode = 'practice'
          AND state IN ('composing', 'connecting', 'in_progress', 'reconnecting', 'finalizing', 'evaluating');
    RETURN QUERY SELECT 'practice transcript events', 'erase', count(*) FROM interview.control_events
        WHERE candidate_id = p_person AND mode = 'practice';
    RETURN QUERY SELECT 'practice evaluations', 'erase', count(*) FROM evaluation.results
        WHERE candidate_id = p_person AND mode = 'practice';
    RETURN QUERY SELECT 'competency readings', 'erase', count(*) FROM progression.observations
        WHERE candidate_id = p_person AND mode = 'practice';
    RETURN QUERY SELECT 'goals', 'erase', count(*) FROM progression.goals WHERE candidate_id = p_person;
    RETURN QUERY SELECT 'personal requirements', 'erase', count(*) FROM progression.personal_requirements
        WHERE candidate_id = p_person;
    RETURN QUERY SELECT 'profile', 'erase', count(*) FROM candidate.profiles WHERE user_id = p_person;
    RETURN QUERY SELECT 'documents', 'erase', count(*) FROM candidate.documents
        WHERE user_id = p_person AND state <> 'deleted';
    RETURN QUERY SELECT 'extracted facts', 'erase', count(*) FROM candidate.extracted_facts WHERE user_id = p_person;
    RETURN QUERY SELECT 'data export copies', 'erase', count(*) FROM privacy.exports
        WHERE user_id = p_person AND purged_at IS NULL;

    RETURN QUERY SELECT 'screening interviews (an employer''s hiring record)', 'keep', count(*)
        FROM interview.sessions WHERE candidate_id = p_person AND mode = 'screening';
    RETURN QUERY SELECT 'the account', 'keep', count(*) FROM identity.users WHERE id = p_person;

    PERFORM set_config('app.user_id', '', true);
END;
$$;

COMMENT ON FUNCTION privacy.erasure_scope(uuid) IS
    'What a practice erasure of one person would remove and keep, for the '
    'operator''s plan and for reconciliation afterwards.';

-- ───────────────────────────────────────────────────────────── the erasure

CREATE FUNCTION privacy.erase_person_practice(p_person uuid)
RETURNS TABLE (area text, removed bigint)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
SET lock_timeout = '3s'
AS $$
DECLARE
    v_session uuid;
    v_roots   uuid[];
    v_count   bigint;
    v_total   bigint := 0;
    v_table   text;
    v_tables  text[] := ARRAY[
        'progression.goal_milestones', 'progression.readiness_competencies',
        'progression.readiness_snapshots', 'progression.confidence_self_reports',
        'progression.requirement_outcomes', 'progression.requirement_criteria',
        'progression.personal_requirements', 'progression.personalisation',
        'progression.goals', 'progression.observations',
        'candidate.extracted_facts', 'candidate.documents', 'candidate.practice_sessions',
        'candidate.profiles'];
    v_guards text[][] := ARRAY[
        ARRAY['progression.goal_milestones', 'goal_milestones_append_only'],
        ARRAY['progression.observations', 'observations_append_only'],
        ARRAY['progression.readiness_competencies', 'readiness_competencies_append_only'],
        ARRAY['progression.readiness_snapshots', 'readiness_snapshots_append_only']];
    v_guard text[];
BEGIN
    -- A named operator, working a planned deletion, with the person frozen.
    IF NULLIF(current_setting('app.operator_id', true), '') IS NULL THEN
        RAISE EXCEPTION 'a person''s practice is erased by a named operator'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM privacy.freezes f JOIN privacy.deletions d ON d.request_id = f.request_id
                   WHERE f.user_id = p_person AND d.user_id = p_person AND d.completed_at IS NULL) THEN
        RAISE EXCEPTION 'erasure needs a planned deletion with the person frozen'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;

    -- Every practice session, through 0087's function, acting as the person,
    -- which is that function's authority. A retake goes with the session it
    -- retook, so only the roots are asked for.
    PERFORM set_config('app.user_id', p_person::text, true);
    PERFORM set_config('app.tenant_id', '', true);
    -- Collected first: the session function alters interview.sessions, which
    -- PostgreSQL refuses while a loop here still holds a query open on it.
    SELECT coalesce(array_agg(s.id), '{}') INTO v_roots FROM interview.sessions s
    WHERE s.candidate_id = p_person AND s.mode = 'practice'
      AND NOT EXISTS (SELECT 1 FROM interview.redos r WHERE r.redo_session_id = s.id);
    FOREACH v_session IN ARRAY v_roots
    LOOP
        SELECT coalesce(sum(e.removed), 0) INTO v_count
        FROM interview.erase_practice_session(v_session) e WHERE e.area = 'sessions';
        v_total := v_total + v_count;
    END LOOP;
    area := 'practice sessions'; removed := v_total; RETURN NEXT;

    -- What is not tied to a session.
    FOREACH v_table IN ARRAY v_tables LOOP
        EXECUTE format('ALTER TABLE %s NO FORCE ROW LEVEL SECURITY', v_table);
    END LOOP;
    FOREACH v_guard SLICE 1 IN ARRAY v_guards LOOP
        EXECUTE format('ALTER TABLE %s DISABLE TRIGGER %I', v_guard[1], v_guard[2]);
    END LOOP;

    DELETE FROM progression.goal_milestones WHERE candidate_id = p_person;
    DELETE FROM progression.readiness_competencies WHERE candidate_id = p_person AND mode = 'practice';
    DELETE FROM progression.readiness_snapshots WHERE candidate_id = p_person AND mode = 'practice';
    DELETE FROM progression.confidence_self_reports WHERE candidate_id = p_person;
    DELETE FROM progression.requirement_outcomes WHERE candidate_id = p_person;
    DELETE FROM progression.requirement_criteria WHERE candidate_id = p_person;
    DELETE FROM progression.personal_requirements WHERE candidate_id = p_person;
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'personal requirements'; removed := v_count; RETURN NEXT;
    DELETE FROM progression.personalisation WHERE candidate_id = p_person;
    DELETE FROM progression.goals WHERE candidate_id = p_person;
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'goals'; removed := v_count; RETURN NEXT;
    DELETE FROM progression.observations WHERE candidate_id = p_person AND mode = 'practice';

    DELETE FROM candidate.extracted_facts WHERE user_id = p_person;
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'extracted facts'; removed := v_count; RETURN NEXT;
    -- A document row is never destroyed (migration 0017): it records a digest
    -- something may have pinned. It is marked deleted, as deleting a document
    -- in the product does, and its file goes with the rest of the person's
    -- storage. What it said lives in the extracted facts, deleted above.
    UPDATE candidate.documents SET state = 'deleted', deleted_at = now()
    WHERE user_id = p_person AND state <> 'deleted';
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'documents'; removed := v_count; RETURN NEXT;
    DELETE FROM candidate.practice_sessions WHERE user_id = p_person;
    DELETE FROM candidate.profiles WHERE user_id = p_person;
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'profile'; removed := v_count; RETURN NEXT;

    FOREACH v_guard SLICE 1 IN ARRAY v_guards LOOP
        EXECUTE format('ALTER TABLE %s ENABLE TRIGGER %I', v_guard[1], v_guard[2]);
    END LOOP;
    FOREACH v_table IN ARRAY v_tables LOOP
        EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', v_table);
    END LOOP;

    -- A data export is a copy of all of the above; it is emptied, the way
    -- expiry empties it, keeping the record that one was made.
    UPDATE privacy.exports SET body = NULL, purged_at = now()
    WHERE user_id = p_person AND purged_at IS NULL;
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'data export copies'; removed := v_count; RETURN NEXT;

    PERFORM set_config('app.user_id', '', true);
END;
$$;

COMMENT ON FUNCTION privacy.erase_person_practice(uuid) IS
    'Erases one frozen person''s practice data for a planned deletion: every '
    'practice session through interview.erase_practice_session, then goals, '
    'requirements, readiness, profile, documents and facts, and export copies.';

REVOKE ALL ON FUNCTION privacy.erasure_scope(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION privacy.erase_person_practice(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION privacy.erasure_scope(uuid) TO prepeet_app;
GRANT EXECUTE ON FUNCTION privacy.erase_person_practice(uuid) TO prepeet_app;
