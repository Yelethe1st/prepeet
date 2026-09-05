-- 0073: how many model attempts nobody can account for.
--
-- 0072 stored usage per proposal and per session, nullable, so an unmeasured
-- interview would not read as a free one. That is only half the guarantee.
--
-- A session where two attempts reported and one did not has a total, and that
-- total is a floor rather than a total. Without this column a reader cannot
-- tell it from a complete one, and a floor presented as a total is treated as
-- a total: the route that under-reports looks like the cheap one, which is the
-- exact wrong conclusion to draw about the route nobody can account for.
--
-- So the pair is the answer, never either alone: how much, and how much of it
-- is known.
--
-- Implements part of ICT-03.

ALTER TABLE interview.loop_metrics
    ADD COLUMN proposals_with_unknown_usage integer
        CHECK (proposals_with_unknown_usage >= 0);

COMMENT ON COLUMN interview.loop_metrics.proposals_with_unknown_usage IS
    'Model attempts whose provider reported no usage. Zero beside a total '
    'means the total is complete; anything else means it understates the '
    'interview by an unknown amount.';
