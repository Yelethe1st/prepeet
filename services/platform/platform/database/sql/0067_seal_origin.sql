-- 0067: which ending sealed the session.
--
-- ICT-10. Five things can end an interview: the candidate closing it in the
-- browser, the interviewer deciding the plan is done, the hard deadline, a
-- retake's single answer landing, and a reconnection grace window lapsing.
-- All five converge on one idempotent seal, which is what stops two of them
-- racing into two different records of one interview.
--
-- Converging them makes the endings indistinguishable in the record unless
-- the record says which one it was, and the difference matters to a person
-- reading it afterwards. An interview the candidate ended and one the clock
-- ended look identical from the transcript, and only one of them is a
-- candidate who chose to stop.
--
-- The completion kind on the outbox event stays as it is: evaluation needs to
-- know a finished interview from an abandoned one, and that is a different
-- and coarser question than who asked for the ending.
--
-- Existing rows predate the distinction and say so rather than claiming an
-- origin nobody recorded.
--
-- Implements part of ICT-10.

ALTER TABLE interview.seals
    ADD COLUMN sealed_by text NOT NULL DEFAULT 'unrecorded'
        CHECK (sealed_by IN ('candidate', 'interviewer', 'deadline',
                             'retake', 'grace_expiry', 'unrecorded'));

COMMENT ON COLUMN interview.seals.sealed_by IS
    'Which ending sealed this session. An interview the candidate ended and '
    'one the clock ended are identical in the transcript and are not the same '
    'thing. "unrecorded" is for rows written before the distinction existed.';
