-- 0098: the compatible-advance rule and speculation (ICT-19, ADR-0023
-- decision 4).
--
-- The agent may now generate the next question during the pause in an
-- answer, and Go may admit that question after the answer's boundary moved
-- the cursor, under a rule that admits nothing else. Two things follow:
--
-- Which rule admitted each accepted proposal is recorded beside its result,
-- so a reviewer can see that a question was allowed by the compatible-advance
-- rule rather than at the exact cursor. Null for a refusal, and for every
-- outcome recorded before this migration.
--
-- How speculation fared per session is kept beside the other loop lines, as
-- one jsonb object {replies, started, hits, discards, refusals, hit_rate,
-- discard_rate, refusal_rate}. Null means the session never speculated.

ALTER TABLE interview.proposal_outcome
    ADD COLUMN admitted_by text
        CHECK (admitted_by IS NULL OR admitted_by IN ('exact_cursor', 'compatible_advance'));

COMMENT ON COLUMN interview.proposal_outcome.admitted_by IS
    'Which rule admitted an accepted proposal (ICT-19): exact_cursor or compatible_advance. '
    'Null for a refusal.';

ALTER TABLE interview.loop_metrics
    ADD COLUMN speculation jsonb
        CHECK (speculation IS NULL OR jsonb_typeof(speculation) = 'object');

COMMENT ON COLUMN interview.loop_metrics.speculation IS
    'Speculation totals (ICT-19): replies, started, hits, discards, refusals and their rates. '
    'Null when the session never speculated.';
