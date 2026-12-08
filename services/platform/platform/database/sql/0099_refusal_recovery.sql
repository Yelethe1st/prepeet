-- 0099: recoveries after a second refused proposal (ADR-0030).
--
-- When the model's proposal and its reconsideration are both refused, the
-- agent proposes the plan's own question once, on the route
-- interviewer-recovery. The route is already stored with every judgement, so
-- the counts are derived at seal from proposal_outcome and kept beside the
-- other loop lines, as one jsonb object {proposed, asked, stale, refused}.
--
-- refused is the number that matters most: a recovery refused as well is a
-- candidate who finished an answer and heard nothing. A rising rate is a
-- signal about the model route, which is why it is measured rather than left
-- for somebody to notice.
--
-- Null means the session never needed a recovery. Back-filling zeroes would
-- claim a measurement nobody made.

ALTER TABLE interview.loop_metrics
    ADD COLUMN refusal_recovery jsonb
        CHECK (refusal_recovery IS NULL OR jsonb_typeof(refusal_recovery) = 'object');

COMMENT ON COLUMN interview.loop_metrics.refusal_recovery IS
    'Recoveries after two refused proposals (ADR-0030): proposed, asked, stale and refused. '
    'Null when the session never needed one.';
