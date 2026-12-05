-- 0096: how the semantic close behaved, per session (ICT-18, ADR-0023).
--
-- The agent may close an answer early when its classifier reads the words as
-- finished and silence passes a short floor. That is only worth doing if the
-- candidate had in fact finished, so each session counts the answers closed
-- this way and those the candidate carried on with before the reply ended. In
-- shadow the agent closes nothing and counts what it would have done, which is
-- how the threshold is chosen before anybody is cut off by it.
--
-- One jsonb object {closed, resumed, shadow_would_close, shadow_resumed},
-- counts only. Null means the classifier never closed or shadowed an answer in
-- the session: unmeasured, rather than measured and zero.

ALTER TABLE interview.loop_metrics
    ADD COLUMN semantic_close jsonb
        CHECK (semantic_close IS NULL OR jsonb_typeof(semantic_close) = 'object');

COMMENT ON COLUMN interview.loop_metrics.semantic_close IS
    'Semantic close counts (ICT-18): closed, resumed, shadow_would_close, '
    'shadow_resumed. Null when the classifier never acted in the session.';
