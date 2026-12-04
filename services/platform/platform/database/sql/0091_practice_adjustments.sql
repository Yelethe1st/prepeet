-- 0091: the accessibility choices a practice session runs with.
--
-- PRO-01's middle box: accessibility preferences set on the profile are
-- honoured by the prepare and live screens by default. The prepare screen
-- arrives with the profile's captions and extended thinking time switched
-- on, and the candidate may change them for this one session. Until now
-- that choice went nowhere: the live screen opened with its own defaults,
-- and the interviewer's pacing read accommodations only from the screening
-- record, so "extra thinking time" on a practice session changed nothing
-- the interviewer did.
--
-- The choice is recorded on the session rather than read from the profile
-- at run time, because the profile is the default and the prepare screen is
-- where this session's answer is given. Reading the profile mid-interview
-- would let an edit in another tab change the clock under a running answer.
--
-- Writable only while the session is ready, which is the prepare screen's
-- whole window, and fixed from the moment the interview starts: a pacing
-- policy that changed under a running interview would measure the candidate
-- against two clocks. Pacing is resolved from these columns on every
-- request, so the policy survives a reconnection and an agent restart for
-- the same reason the screening accommodations do: there is no in-memory
-- copy to lose.
--
-- Practice only, by CHECK. Screening adjustments are accommodations a
-- recruiter decides (SCR-06) and they have their own record; a screening row
-- carrying a practice choice would be a second, unreviewed route to the same
-- effect.

ALTER TABLE interview.sessions
    ADD COLUMN practice_captions     boolean NOT NULL DEFAULT false,
    ADD COLUMN practice_push_to_talk boolean NOT NULL DEFAULT false,
    ADD COLUMN practice_extra_time   boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT sessions_practice_adjustments_practice_only
        CHECK (mode = 'practice'
               OR NOT (practice_captions OR practice_push_to_talk OR practice_extra_time));

COMMENT ON COLUMN interview.sessions.practice_captions IS
    'Captions chosen on the prepare screen for this practice session. '
    'Fixed once the session leaves ready.';
COMMENT ON COLUMN interview.sessions.practice_push_to_talk IS
    'Push-to-talk chosen on the prepare screen for this practice session. '
    'Fixed once the session leaves ready.';
COMMENT ON COLUMN interview.sessions.practice_extra_time IS
    'Extended thinking time chosen on the prepare screen for this practice '
    'session. Fixed once the session leaves ready.';

CREATE FUNCTION interview.refuse_adjustment_change_after_start()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.state <> 'ready'
       AND (NEW.practice_captions     IS DISTINCT FROM OLD.practice_captions
         OR NEW.practice_push_to_talk IS DISTINCT FROM OLD.practice_push_to_talk
         OR NEW.practice_extra_time   IS DISTINCT FROM OLD.practice_extra_time) THEN
        RAISE EXCEPTION 'interview.sessions practice adjustments are fixed once the session leaves ready';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER sessions_adjustments_fixed_after_start
    BEFORE UPDATE ON interview.sessions
    FOR EACH ROW EXECUTE FUNCTION interview.refuse_adjustment_change_after_start();
