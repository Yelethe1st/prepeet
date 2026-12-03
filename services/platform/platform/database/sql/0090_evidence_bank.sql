-- 0090: the private practice evidence bank (PRO-05).
--
-- The candidate's own written-up examples, in Situation, Task, Action and
-- Result form, that they rehearse from. Notes they wrote, not scores we
-- gave them: nothing in evaluation, readiness or progression reads this
-- table, so deleting an example changes no result, and the product says so.
--
-- Excluded from employer access by construction rather than by filtering,
-- which is PRO-05's second box. There is no tenant column, the one policy
-- admits only the owner and only with no tenant context set, and the same
-- tripwire the profile carries refuses any write made under a tenant
-- context even by the owner. No tenant-scoped code path has a way to name
-- a row here.
--
-- The privacy workflow learns about the table in the same change rather
-- than later. A deletion freeze refuses new examples (0088's trigger),
-- the erasure plan counts them, and the erasure removes them; both
-- functions are replaced whole, with one area added, because each lists
-- its tables explicitly and that is what makes its answer auditable.
--
-- Implements PRO-05.

CREATE TABLE candidate.evidence_examples (
    id          uuid        PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES identity.users (id),

    -- A short name the candidate recognises the story by.
    title       text        NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 120),

    -- The competency it evidences, by the catalogue's name for it, or NULL
    -- when the candidate has not said. A label for their own filing, never
    -- a link to a reading, which is why it is the name a person reads rather
    -- than an identifier something could join on.
    competency  text        CHECK (length(competency) <= 120),

    -- STAR. Each may be empty while the example is a draft: a half-written
    -- example is a normal state, and refusing it would lose the half.
    situation   text        NOT NULL DEFAULT '' CHECK (length(situation) <= 2000),
    task        text        NOT NULL DEFAULT '' CHECK (length(task) <= 2000),
    action      text        NOT NULL DEFAULT '' CHECK (length(action) <= 2000),
    result      text        NOT NULL DEFAULT '' CHECK (length(result) <= 2000),

    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX evidence_examples_owner ON candidate.evidence_examples (user_id, updated_at DESC);

COMMENT ON TABLE candidate.evidence_examples IS
    'The candidate''s private evidence bank: written-up STAR examples they '
    'rehearse from. Owner-scoped, no tenant column, read by nothing that '
    'evaluates. PRO-05.';

ALTER TABLE candidate.evidence_examples ENABLE ROW LEVEL SECURITY;
ALTER TABLE candidate.evidence_examples FORCE ROW LEVEL SECURITY;

CREATE POLICY evidence_examples_owner ON candidate.evidence_examples
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

CREATE TRIGGER evidence_examples_no_tenant_context
    BEFORE INSERT OR UPDATE OR DELETE ON candidate.evidence_examples
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_tenant_context();

CREATE TRIGGER evidence_examples_refuse_while_frozen BEFORE INSERT OR UPDATE ON candidate.evidence_examples
    FOR EACH ROW EXECUTE FUNCTION privacy.refuse_while_frozen('user_id');

GRANT SELECT, INSERT, UPDATE, DELETE ON candidate.evidence_examples TO prepeet_app;

-- ───────────────────────────────────────────── the erasure, one area wider

CREATE OR REPLACE FUNCTION privacy.erasure_scope(p_person uuid)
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
    RETURN QUERY SELECT 'evidence bank examples', 'erase', count(*) FROM candidate.evidence_examples
        WHERE user_id = p_person;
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


CREATE OR REPLACE FUNCTION privacy.erase_person_practice(p_person uuid)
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
        'candidate.evidence_examples', 'candidate.profiles'];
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
    DELETE FROM candidate.evidence_examples WHERE user_id = p_person;
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'evidence bank examples'; removed := v_count; RETURN NEXT;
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
    'requirements, readiness, profile, evidence bank, documents and facts, '
    'and export copies.';
