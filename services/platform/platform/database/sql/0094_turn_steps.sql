-- 0094: where each reply's time went, per session (ICT-16, ADR-0023).
--
-- decisions_measured, median_decision_ms and slowest_decision_ms say whether
-- a reply was slow, from the model's own latency. They cannot say which step
-- spent the time: the silence the answer waited, the calls to the platform,
-- the model, or the voice. ADR-0023's changes are each aimed at one of those
-- steps and are judged against this.
--
-- One jsonb object keyed by step, each value {measured, median_ms, p95_ms},
-- because the set of steps is the agent's and may grow; a column per step
-- would need a migration for every new one. Durations and counts only, never
-- text. Null means the session's agent recorded no timings: unmeasured,
-- rather than measured and empty.

ALTER TABLE interview.loop_metrics
    ADD COLUMN turn_steps jsonb CHECK (turn_steps IS NULL OR jsonb_typeof(turn_steps) = 'object');

COMMENT ON COLUMN interview.loop_metrics.turn_steps IS
    'Per-step reply timings (ICT-16): step -> {measured, median_ms, p95_ms}. '
    'end_to_first_audio is also split by how the answer closed. Null when '
    'the agent recorded none.';
