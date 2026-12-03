-- 0087: a candidate deletes one of their own practice sessions.
--
-- Practice is the candidate's own (IAM-06), and "remove that session, keep
-- my progress" is the deletion people actually want, far more often than
-- erasing everything. This is that, and nothing wider: one practice
-- session, the retakes made from it, and everything derived from them,
-- removed in one transaction, with what remains recalculated by the reads
-- that already work from what remains.
--
-- What goes, for the session and its retakes:
--   interview   the session, its bundle, attempts, control events (the
--               transcript), seal, media track records, and the runtime,
--               directive, interruption, metrics and grounding rows that
--               cascade from it;
--   evaluation  the result, evidence, contradictions, assessment,
--               articulation, stage outcomes, coaching rewrite and insight
--               feedback;
--   progression the competency observations it produced, the requirement
--               outcomes and confidence self-reports it carried, any
--               readiness snapshot that rests on one of its observations,
--               and any goal milestone it earned.
--
-- What is recalculated, and how: nothing here writes a new figure. Goal
-- progress, skill standing, the delivery baseline and practice cadence are
-- all derived on read from the observations and analyses that remain, so
-- the next read is the recalculation. A milestone the deleted session
-- earned is removed with its evidence; if what remains still reaches that
-- band, the next goal read earns it again, dated and evidenced by what
-- remains, which is the truthful history once the session is gone. Goals
-- themselves stay: the candidate set them, and a session is not a goal.
--
-- What stays: the audit trail of what happened to the session (identifiers
-- only, never content), and the session's recording files until the worker
-- removes them from the object store on the event this deletion publishes,
-- which is how a file deletion that fails is retried rather than lost.
--
-- How the append-only guards are passed. Twelve of these tables refuse
-- DELETE by trigger, and every one forces row-level security on its owner.
-- Both are right for every other writer, so they are lifted only here: a
-- SECURITY DEFINER function, owned by the role that owns the tables, which
-- turns the named triggers and the forcing off, deletes exactly the rows
-- named, and turns both back on before it returns, inside the caller's
-- transaction. The catalogue changes are invisible to every other session
-- until commit, by which time they are undone, and the ACCESS EXCLUSIVE
-- locks they take keep every other writer out meanwhile, so there is no
-- moment at which another transaction sees an unguarded table. The cost is
-- that the lock blocks those tables for the length of one deletion; DEC-37
-- records it and the alternative, per-table erasure policies, if it is ever
-- felt.
--
-- Implements part of SEC-06 (per-session deletion, DEC-37).

CREATE FUNCTION interview.erase_practice_session(p_session uuid)
-- Each row is one area and how many rows left it; every row also names the
-- sessions removed, so the caller can publish them without a second read.
RETURNS TABLE (area text, removed bigint, session_ids uuid[])
LANGUAGE plpgsql
SECURITY DEFINER
-- Fixed, so nothing the caller sets can redirect a name in here.
SET search_path = pg_catalog, pg_temp
-- A deletion that cannot get its locks promptly fails, and the person is
-- told to try again, rather than queueing every interview behind it.
SET lock_timeout = '3s'
AS $$
DECLARE
    v_candidate uuid := NULLIF(current_setting('app.user_id', true), '')::uuid;
    v_sessions  uuid[];
    v_snapshots uuid[];
    v_state     text;
    v_count     bigint;
    v_table     text;
    -- Every table a row is deleted from, so its forcing can be lifted and
    -- restored. Order does not matter here; the deletes below have their own.
    v_tables text[] := ARRAY[
        'progression.goal_milestones', 'progression.readiness_competencies',
        'progression.readiness_snapshots', 'progression.confidence_self_reports',
        'progression.requirement_outcomes', 'progression.observations',
        'evaluation.coaching_rewrite', 'evaluation.insight_feedback',
        'evaluation.contradictions', 'evaluation.evidence_spans',
        'evaluation.stage_outcomes', 'evaluation.articulation',
        'evaluation.assessments', 'evaluation.results',
        'interview.proposal_outcome', 'interview.directive', 'interview.grounding_pin',
        'interview.interruption', 'interview.loop_metrics', 'interview.runtime_snapshot',
        'interview.media_tracks', 'interview.seals', 'interview.control_events',
        'interview.attempts', 'interview.session_bundles', 'interview.redos',
        'interview.sessions'];
    -- The append-only triggers, as table and trigger name.
    v_guards text[][] := ARRAY[
        ARRAY['interview.control_events', 'control_events_append_only'],
        ARRAY['interview.media_tracks', 'media_tracks_resolve_once'],
        ARRAY['interview.seals', 'seals_immutable'],
        ARRAY['interview.session_bundles', 'session_bundles_frozen'],
        ARRAY['evaluation.results', 'results_immutable'],
        ARRAY['evaluation.articulation', 'articulation_immutable'],
        ARRAY['evaluation.coaching_rewrite', 'coaching_rewrite_immutable'],
        ARRAY['evaluation.stage_outcomes', 'stage_outcomes_append_only'],
        ARRAY['progression.goal_milestones', 'goal_milestones_append_only'],
        ARRAY['progression.observations', 'observations_append_only'],
        ARRAY['progression.readiness_competencies', 'readiness_competencies_append_only'],
        ARRAY['progression.readiness_snapshots', 'readiness_snapshots_append_only']];
    v_guard text[];
BEGIN
    -- The candidate, as themselves, and nobody else: the caller's own scope
    -- is the authority, exactly as for every practice read.
    IF v_candidate IS NULL OR NULLIF(current_setting('app.tenant_id', true), '') IS NOT NULL THEN
        RAISE EXCEPTION 'a practice session is deleted by its candidate, under no tenant'
            USING ERRCODE = 'insufficient_privilege';
    END IF;

    SELECT s.state INTO v_state FROM interview.sessions s
    WHERE s.id = p_session AND s.candidate_id = v_candidate AND s.mode = 'practice';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no such practice session' USING ERRCODE = 'no_data_found';
    END IF;

    -- The session and every retake made from it, however deep: a retake is
    -- an answer to one of its questions and means nothing without it.
    WITH RECURSIVE tree(id) AS (
        SELECT p_session
        UNION
        SELECT r.redo_session_id FROM interview.redos r JOIN tree t ON r.parent_session_id = t.id
        WHERE r.candidate_id = v_candidate
    )
    SELECT array_agg(id) INTO v_sessions FROM tree;
    session_ids := v_sessions;

    -- Only a session nothing is working on. A running interview, or one a
    -- worker is sealing, evaluating or composing, would be written into
    -- after this deleted it.
    IF EXISTS (
        SELECT 1 FROM interview.sessions s
        WHERE s.id = ANY(v_sessions)
          AND s.state IN ('composing', 'connecting', 'in_progress', 'reconnecting',
                          'finalizing', 'evaluating')
    ) THEN
        RAISE EXCEPTION 'SESSION_BUSY: the session or one of its retakes is still being worked on'
            USING ERRCODE = 'object_in_use';
    END IF;

    -- Lift, for this transaction only.
    FOREACH v_table IN ARRAY v_tables LOOP
        EXECUTE format('ALTER TABLE %s NO FORCE ROW LEVEL SECURITY', v_table);
    END LOOP;
    FOREACH v_guard SLICE 1 IN ARRAY v_guards LOOP
        EXECUTE format('ALTER TABLE %s DISABLE TRIGGER %I', v_guard[1], v_guard[2]);
    END LOOP;

    -- progression: what the session earned and recorded.
    DELETE FROM progression.goal_milestones m
    WHERE m.candidate_id = v_candidate
      AND (m.observation_id IN (SELECT o.id FROM progression.observations o
                                WHERE o.session_id = ANY(v_sessions) AND o.candidate_id = v_candidate)
           OR m.evidence_ref IN (SELECT a.id::text FROM evaluation.articulation a
                                 WHERE a.session_id = ANY(v_sessions) AND a.candidate_id = v_candidate));
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'goal milestones'; removed := v_count; RETURN NEXT;

    -- A readiness snapshot is one reading against one standard; one that
    -- rests on a deleted observation is no longer true, and goes whole.
    -- Held in a variable rather than a temporary table, which would be a
    -- table the isolation suite has to account for.
    SELECT coalesce(array_agg(DISTINCT c.snapshot_id), '{}') INTO v_snapshots
    FROM progression.readiness_competencies c
    WHERE c.candidate_id = v_candidate
      AND c.observation_id IN (SELECT o.id FROM progression.observations o
                               WHERE o.session_id = ANY(v_sessions) AND o.candidate_id = v_candidate);
    DELETE FROM progression.readiness_competencies c WHERE c.snapshot_id = ANY(v_snapshots);
    DELETE FROM progression.readiness_snapshots s WHERE s.id = ANY(v_snapshots);
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'readiness snapshots'; removed := v_count; RETURN NEXT;

    DELETE FROM progression.confidence_self_reports r
    WHERE r.candidate_id = v_candidate AND r.session_id = ANY(v_sessions);
    DELETE FROM progression.requirement_outcomes r
    WHERE r.candidate_id = v_candidate AND r.session_id = ANY(v_sessions);
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'requirement outcomes'; removed := v_count; RETURN NEXT;

    DELETE FROM progression.observations o
    WHERE o.candidate_id = v_candidate AND o.session_id = ANY(v_sessions);
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'competency observations'; removed := v_count; RETURN NEXT;

    -- evaluation: the session's results and everything beside them.
    DELETE FROM evaluation.coaching_rewrite e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.insight_feedback e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.contradictions e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.evidence_spans e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.stage_outcomes e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.articulation e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.assessments e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    DELETE FROM evaluation.results e WHERE e.candidate_id = v_candidate AND e.session_id = ANY(v_sessions);
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'evaluations'; removed := v_count; RETURN NEXT;

    -- interview: the session itself. Runtime, directive, interruption,
    -- metrics, proposal and grounding rows cascade from it.
    DELETE FROM interview.control_events e WHERE e.session_id = ANY(v_sessions);
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'transcript events'; removed := v_count; RETURN NEXT;
    DELETE FROM interview.attempts e WHERE e.session_id = ANY(v_sessions);
    DELETE FROM interview.media_tracks e WHERE e.session_id = ANY(v_sessions);
    DELETE FROM interview.seals e WHERE e.session_id = ANY(v_sessions);
    DELETE FROM interview.session_bundles e WHERE e.session_id = ANY(v_sessions);
    DELETE FROM interview.redos r
    WHERE r.parent_session_id = ANY(v_sessions) OR r.redo_session_id = ANY(v_sessions);
    DELETE FROM interview.sessions s
    WHERE s.id = ANY(v_sessions) AND s.candidate_id = v_candidate AND s.mode = 'practice';
    GET DIAGNOSTICS v_count = ROW_COUNT;
    area := 'sessions'; removed := v_count; RETURN NEXT;

    -- Restore, before anything else can see the tables.
    FOREACH v_guard SLICE 1 IN ARRAY v_guards LOOP
        EXECUTE format('ALTER TABLE %s ENABLE TRIGGER %I', v_guard[1], v_guard[2]);
    END LOOP;
    FOREACH v_table IN ARRAY v_tables LOOP
        EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', v_table);
    END LOOP;
END;
$$;

COMMENT ON FUNCTION interview.erase_practice_session(uuid) IS
    'Deletes one of the calling candidate''s own practice sessions, its '
    'retakes, and everything derived from them, lifting the append-only '
    'guards for that transaction only. The one door through which those '
    'tables lose a row.';

-- The application calls it; nothing else may.
REVOKE ALL ON FUNCTION interview.erase_practice_session(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION interview.erase_practice_session(uuid) TO prepeet_app;
