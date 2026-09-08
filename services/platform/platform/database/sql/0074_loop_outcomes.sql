-- 0074: the measures criterion 20 names that nothing measured, and the
-- objectives checked against them.
--
-- The specification lists nine things to monitor with rollback: latency,
-- repetition, fallback, coverage, interruption, reconstruction, completion,
-- cost and fairness. Six had a column. Coverage was never stored - how many of
-- the plan's required opportunities were given, and how many were closed by
-- the clock - so a controller that ran out of time on every third candidate
-- would have looked, in aggregate, like one that did not. Reconstruction was
-- never stored either, so an agent restarting mid-interview left no count. And
-- the three objectives that must be zero - a question spoken twice, a
-- question spoken that nothing approved, a disclosure the interview owed and
-- skipped - were computed by nothing and stored nowhere, so the runbook's
-- promise that they are "monitored" was a sentence.
--
-- Nullable with no defaults, for the reason 0070 and 0072 gave: a session
-- measured before these existed keeps its row and simply has none of these,
-- and back-filling zeroes would read every old interview as a perfect one.
--
-- objective_breaches is the checker's own output, stored beside the numbers
-- it was computed from so a reader does not recompute an objective against a
-- target that has since moved. Empty array means checked and met; null means
-- never checked.
--
-- Implements part of ICT-03 and criterion 20.

ALTER TABLE interview.loop_metrics
    ADD COLUMN required_items              integer CHECK (required_items >= 0),
    ADD COLUMN required_reached            integer CHECK (required_reached >= 0),
    ADD COLUMN closed_by_time              integer CHECK (closed_by_time >= 0),
    ADD COLUMN reconstructions             integer CHECK (reconstructions >= 0),
    ADD COLUMN route_fallbacks             integer CHECK (route_fallbacks >= 0),
    ADD COLUMN skipped_disclosures         integer CHECK (skipped_disclosures >= 0),
    ADD COLUMN duplicate_spoken_questions  integer CHECK (duplicate_spoken_questions >= 0),
    ADD COLUMN unapproved_spoken_questions integer CHECK (unapproved_spoken_questions >= 0),
    ADD COLUMN objective_breaches          jsonb;

COMMENT ON COLUMN interview.loop_metrics.required_reached IS
    'Required coverage items given at least their first opportunity. Against '
    'required_items it is the coverage rate the rollout is judged by, and it '
    'is a fact about the interview and never about the candidate.';
COMMENT ON COLUMN interview.loop_metrics.closed_by_time IS
    'Required items the clock closed before they were reached.';
COMMENT ON COLUMN interview.loop_metrics.reconstructions IS
    'Times an agent joined this session with state to rebuild.';
COMMENT ON COLUMN interview.loop_metrics.skipped_disclosures IS
    'Required disclosures the plan named that were never given. The target is zero.';
COMMENT ON COLUMN interview.loop_metrics.duplicate_spoken_questions IS
    'Questions the interviewer spoke twice in the same words. The target is zero.';
COMMENT ON COLUMN interview.loop_metrics.unapproved_spoken_questions IS
    'Controlled sessions only: interviewer utterances no accepted directive authorized. The target is zero.';
COMMENT ON COLUMN interview.loop_metrics.objective_breaches IS
    'The objectives this session missed, as the checker reported them. Empty means checked and met; null means never checked.';
