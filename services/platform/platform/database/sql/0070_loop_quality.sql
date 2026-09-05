-- 0070: the controller's own quality, beside the counts already measured.
--
-- The first measurement (0068) recorded what the interview did. These record
-- how well the controller did it, which is a different question and the one a
-- rollout actually has to answer: a route whose proposals are refused a third
-- of the time is one to see before a candidate does.
--
-- Stale and terminal refusals are separate columns because they mean different
-- things about a route. Stale is thinking too slowly to keep up with the
-- conversation; terminal is producing something it may not say. Summing them
-- would hide which problem a boundary has.
--
-- Silence and explicit endings are separate for the same reason. A session
-- where every turn timed out on silence is one where nobody found the explicit
-- control, which is a usability fact about the product and not one about the
-- candidate.
--
-- Nullable with no default, so a session measured before this existed keeps
-- its row and simply has no quality line. Back-filling zeroes would read as a
-- perfect run.
--
-- Implements part of ICT-03.

ALTER TABLE interview.loop_metrics
    ADD COLUMN proposals_judged             integer CHECK (proposals_judged >= 0),
    ADD COLUMN proposals_accepted           integer CHECK (proposals_accepted >= 0),
    ADD COLUMN proposals_stale              integer CHECK (proposals_stale >= 0),
    ADD COLUMN proposals_refused            integer CHECK (proposals_refused >= 0),
    ADD COLUMN turns_closed_by_silence      integer CHECK (turns_closed_by_silence >= 0),
    ADD COLUMN turns_closed_by_explicit_end integer CHECK (turns_closed_by_explicit_end >= 0),
    ADD COLUMN barge_ins                    integer CHECK (barge_ins >= 0),
    ADD COLUMN reconnections                integer CHECK (reconnections >= 0),
    ADD COLUMN overran_target_seconds       integer CHECK (overran_target_seconds >= 0),
    ADD COLUMN closing_reserve_breach       boolean,
    ADD COLUMN corrections_after_action     integer CHECK (corrections_after_action >= 0);

COMMENT ON COLUMN interview.loop_metrics.proposals_stale IS
    'Proposals refused because the conversation moved while the model was '
    'thinking. Kept apart from terminal refusals: this one says the route is '
    'too slow, the other says it produced something it may not say.';
