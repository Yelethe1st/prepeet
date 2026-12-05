-- 0097: what the provider's prompt cache served the interviewer, per session
-- (ICT-20, ADR-0023).
--
-- The agent now sends the stable part of the interviewer's prompt first and
-- marks it for caching where the provider supports it. Whether that pays is a
-- number: tokens read from the cache are billed at a fraction of the rest, and
-- tokens written to it at a premium. Each reply reports both on its boundary,
-- and the session's totals are kept here beside turn_steps.
--
-- One jsonb object {replies, read_tokens, write_tokens}, counts only. Null
-- means no reply in the session reported a cache count: unmeasured, rather
-- than a cache that never hit.

ALTER TABLE interview.loop_metrics
    ADD COLUMN prompt_cache jsonb
        CHECK (prompt_cache IS NULL OR jsonb_typeof(prompt_cache) = 'object');

COMMENT ON COLUMN interview.loop_metrics.prompt_cache IS
    'Prompt cache totals (ICT-20): replies reporting, read_tokens, write_tokens. '
    'Null when no reply reported a count.';
