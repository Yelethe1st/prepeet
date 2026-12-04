-- 0093: a practice session's recording consent, kept as evidence.
--
-- SEC-04's third box: consent records survive as evidence even after the
-- data they governed is deleted. A practice session's recording consent,
-- what it keeps and the version of the text it was chosen against, was
-- recorded only on the session row (0023). Deleting the session (0087), or
-- the person's practice (0088), deleted the only record of what they had
-- agreed to, which is exactly the evidence the box says must remain.
--
-- So the consent is also written, at the moment it is given, to its own
-- record: one row per practice session, written by a trigger on the
-- session's creation so no code path can create a session and skip it. No
-- foreign key to the session, so the erasures leave it. Append-only, like
-- the improvement consents beside it (0092).
--
-- Screening is not here: what a screening candidate agreed to is the
-- campaign's disclosure acceptance (0044), which practice erasure never
-- touches.

CREATE TABLE candidate.recording_consents (
    session_id           uuid        PRIMARY KEY,
    user_id              uuid        NOT NULL REFERENCES identity.users (id),
    recording_preference text        NOT NULL
        CHECK (recording_preference IN ('audio_and_transcript', 'transcript_only')),
    -- Empty only for a session that predates versioned consent text (0023).
    consent_version      text        NOT NULL,
    given_at             timestamptz NOT NULL
);

CREATE INDEX recording_consents_owner ON candidate.recording_consents (user_id, given_at DESC);

COMMENT ON TABLE candidate.recording_consents IS
    'What each practice session was consented to keep, and against which '
    'consent text version, written when the session is created. Kept as '
    'evidence after the session is erased. SEC-04.';

-- Every practice session that already exists, so the evidence does not begin
-- only with sessions created after this migration. Before row-level security
-- is switched on, because the backfill writes on behalf of every owner.
INSERT INTO candidate.recording_consents
    (session_id, user_id, recording_preference, consent_version, given_at)
SELECT id, candidate_id, recording_preference, consent_version, created_at
FROM interview.sessions
WHERE mode = 'practice';

ALTER TABLE candidate.recording_consents ENABLE ROW LEVEL SECURITY;
ALTER TABLE candidate.recording_consents FORCE ROW LEVEL SECURITY;

CREATE POLICY recording_consents_owner ON candidate.recording_consents
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

CREATE TRIGGER recording_consents_no_tenant_context
    BEFORE INSERT OR UPDATE OR DELETE ON candidate.recording_consents
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_tenant_context();

CREATE TRIGGER recording_consents_append_only
    BEFORE UPDATE OR DELETE ON candidate.recording_consents
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_consent_rewrite();

GRANT SELECT, INSERT ON candidate.recording_consents TO prepeet_app;
REVOKE UPDATE, DELETE ON candidate.recording_consents FROM prepeet_app;

-- Written as the session is created, in the same transaction and under the
-- same owner scope, so the consent and the session it governs begin together.
CREATE FUNCTION interview.record_practice_consent()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.mode = 'practice' THEN
        INSERT INTO candidate.recording_consents
            (session_id, user_id, recording_preference, consent_version, given_at)
        VALUES (NEW.id, NEW.candidate_id, NEW.recording_preference,
                NEW.consent_version, NEW.created_at);
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER sessions_record_practice_consent
    AFTER INSERT ON interview.sessions
    FOR EACH ROW EXECUTE FUNCTION interview.record_practice_consent();
