-- 0082: an interview the system could not carry is its own ending.
--
-- The interviewer's model, recognition or speech can fail past what the
-- interview absorbs, and until now the agent then sealed the session as an
-- ordinary interviewer ending. The record said the plan had finished, so
-- whatever was never asked read as the plan choosing not to ask it, and the
-- candidate was shown results for an interview that had in fact broken.
--
-- provider_failure joins the origins a seal may record. The outbox announces
-- it as terminated, a value the completion contract already carries, so no
-- event consumer changes shape.
--
-- Implements part of the provider-failure blocker in the 2026-09-28 practice
-- implementation review.

ALTER TABLE interview.seals DROP CONSTRAINT seals_sealed_by_check;

ALTER TABLE interview.seals
    ADD CONSTRAINT seals_sealed_by_check
        CHECK (sealed_by IN ('candidate', 'interviewer', 'deadline', 'retake',
                             'grace_expiry', 'provider_failure', 'unrecorded'));
