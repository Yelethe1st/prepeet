-- 0077: a goal may target a delivery dimension, not only a competency.
--
-- PRC-04's second box is that adding a drill to goals creates a real goal
-- rather than a label. A drill exercises a delivery dimension (structure,
-- fluency, precision), and until now a goal could only name a competency,
-- so a drill-origin goal had to borrow a competency it does not measure.
-- A goal whose subject is not what it tracks is the label the ticket is
-- refusing, wearing a row.
--
-- The subject kind is a column rather than an inference from the origin,
-- because the two are different questions. Origin says where a goal came
-- from (a gap, a drill, a choice) and is about the person's story; subject
-- says what it measures and is what the tracking reads. A goal chosen
-- outright can target either.
--
-- competency_id keeps its name and now holds whichever subject identifier
-- applies. Renaming it would rewrite every index, policy and query for a
-- word, and the column comment is where the meaning belongs.

ALTER TABLE progression.goals
    ADD COLUMN subject text NOT NULL DEFAULT 'competency'
        CHECK (subject IN ('competency', 'delivery_dimension'));

COMMENT ON COLUMN progression.goals.subject IS
    'What this goal measures: a rubric competency, or a delivery dimension '
    'from the articulation profile. Decides which history the tracking reads.';

COMMENT ON COLUMN progression.goals.competency_id IS
    'The subject identifier: a competency id, or a delivery dimension name. '
    'Named for the only subject that existed when the table was written.';

-- The subject is fixed for the life of a goal, and now the subject is two
-- columns. Leaving the new one out of the trigger would let a goal change
-- from a competency target to a dimension target while keeping every
-- milestone earned under the old meaning, which is exactly what the
-- trigger exists to refuse.
CREATE OR REPLACE FUNCTION progression.refuse_goal_subject_change()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.id, NEW.candidate_id, NEW.origin, NEW.origin_reference,
        NEW.subject, NEW.competency_id, NEW.target_band, NEW.rubric_reference,
        NEW.bands, NEW.created_at)
       IS DISTINCT FROM
       (OLD.id, OLD.candidate_id, OLD.origin, OLD.origin_reference,
        OLD.subject, OLD.competency_id, OLD.target_band, OLD.rubric_reference,
        OLD.bands, OLD.created_at) THEN
        RAISE EXCEPTION 'a goal''s subject is fixed: change the status, or set a new goal';
    END IF;
    IF OLD.status = 'retired' AND NEW.status <> 'retired' THEN
        RAISE EXCEPTION 'a retired goal stays retired: set a new goal instead';
    END IF;
    NEW.updated_at := now();
    RETURN NEW;
END $$;

-- A milestone's evidence lives wherever its subject's readings live.
--
-- observation_id references progression.observations, which is right for a
-- competency and impossible for a delivery dimension: those readings are
-- articulation analyses in the evaluation context, and a foreign key
-- across a context boundary is the coupling ADR-0005 exists to refuse.
--
-- So the column becomes nullable and a second one carries the reference
-- for everything else, with a check that a milestone always names exactly
-- one piece of evidence. A milestone that cannot say what showed it is a
-- claim about a candidate with nothing behind it, which is the one thing
-- this table must never hold.
ALTER TABLE progression.goal_milestones
    ALTER COLUMN observation_id DROP NOT NULL,
    ADD COLUMN evidence_ref text NOT NULL DEFAULT '',
    ADD CONSTRAINT milestone_names_its_evidence
        CHECK ((observation_id IS NOT NULL) <> (evidence_ref <> ''));

COMMENT ON COLUMN progression.goal_milestones.observation_id IS
    'The competency observation that showed this band. Null for a milestone '
    'whose subject is measured somewhere this context cannot reference.';

COMMENT ON COLUMN progression.goal_milestones.evidence_ref IS
    'What showed this band when it was not a competency observation: the '
    'delivery analysis identifier, carried as provenance rather than as a '
    'foreign key, because it belongs to another context.';
