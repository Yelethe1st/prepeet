-- 0078: telling a candidate their results are ready, once, and not at 3am.
--
-- PRC-05. Three things were missing, and each is one column.
--
-- Once per session. The evidence workflow can retry, the outbox can
-- redeliver, and either would enqueue a second email saying the same thing
-- about the same session. A dedupe key with a unique index makes the second
-- enqueue a no-op rather than a second message, which is the same shape the
-- outbox and the milestones table already use.
--
-- Quiet hours. The queue already drains by next_attempt_at, so a message
-- that should not arrive tonight is enqueued with tomorrow morning's time
-- rather than held anywhere new. What was missing was somewhere for the
-- candidate to say when their night is.
--
-- A preference for this kind of message. notify_practice_reminders is about
-- nudging somebody to practise; being told their own results are ready is a
-- different question and deserves its own answer.

ALTER TABLE notification.emails
    ADD COLUMN dedupe_key text;

COMMENT ON COLUMN notification.emails.dedupe_key IS
    'What this message is about, when sending it twice would be wrong: '
    'results-ready:<session>. Null for messages where a second copy is '
    'correct, such as a fresh sign-in link.';

CREATE UNIQUE INDEX emails_dedupe
    ON notification.emails (dedupe_key)
    WHERE dedupe_key IS NOT NULL;

ALTER TABLE candidate.profiles
    -- Being told your own results are ready. Default true, because a
    -- candidate who asked for an interview is waiting for its outcome, and
    -- the alternative is somebody refreshing a page for twenty minutes.
    ADD COLUMN notify_results boolean NOT NULL DEFAULT true,

    -- Quiet hours in the candidate's own local time, as minutes from
    -- midnight, with the zone that makes them mean something. Minutes
    -- rather than a time, because the arithmetic is minutes and a time
    -- column would invite a date nobody has.
    --
    -- Null start and end means no quiet hours, which is different from a
    -- window of zero length: one is "any time is fine" and the other is a
    -- window somebody set to nothing.
    ADD COLUMN quiet_hours_start_minute integer
        CHECK (quiet_hours_start_minute BETWEEN 0 AND 1439),
    ADD COLUMN quiet_hours_end_minute integer
        CHECK (quiet_hours_end_minute BETWEEN 0 AND 1439),
    ADD COLUMN time_zone text NOT NULL DEFAULT '',

    -- Both ends or neither. A start with no end is a window with no way
    -- out, and code that guesses the missing half would be guessing about
    -- somebody's sleep.
    ADD CONSTRAINT quiet_hours_are_a_window
        CHECK ((quiet_hours_start_minute IS NULL) = (quiet_hours_end_minute IS NULL));

COMMENT ON COLUMN candidate.profiles.quiet_hours_start_minute IS
    'When the candidate would rather not hear from us, in minutes from '
    'local midnight. A window that wraps midnight is normal and is what the '
    'code expects.';

COMMENT ON COLUMN candidate.profiles.time_zone IS
    'The IANA zone the quiet hours are expressed in. Empty means the '
    'candidate has not said, and the window is then applied in UTC rather '
    'than guessed at from an address nobody asked for.';
