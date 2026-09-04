-- 0069: what the interviewer had actually heard when it decided.
--
-- The controller spec's transcript-correction rule: "A correction never erases
-- what the interviewer acted on." A correction arriving after a question was
-- spoken must not rewrite history as though the interviewer had heard the
-- corrected text, because it did not, and the candidate answered the question
-- that was actually asked.
--
-- The state digest is what makes that checkable rather than assumed. It names
-- the exact folded state the proposal was validated against, so a reviewer
-- comparing the corrected transcript against the interview can see that the
-- two differ and know which one the interviewer was working from. Without it,
-- a corrected transcript and the questions asked of it look consistent, and
-- the discrepancy that would explain an odd-looking exchange is invisible.
--
-- Implements part of the spec's "Transcript corrections" section.

ALTER TABLE interview.directive
    ADD COLUMN acted_on_digest text NOT NULL DEFAULT '';

COMMENT ON COLUMN interview.directive.acted_on_digest IS
    'The runtime state digest this directive was validated against: what the '
    'interviewer had actually heard when it decided. A later transcript '
    'correction changes the record and never this.';
