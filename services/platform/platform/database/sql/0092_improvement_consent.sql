-- 0092: the optional consent to use a practice session to improve Prepeet.
--
-- SEC-04, for the one practice consent that can be withdrawn. The prepare
-- screen has always asked it, off unless switched on and separate from the
-- recording consent, and promised "you can change your mind for past
-- sessions at any time in privacy settings". The answer was never sent
-- anywhere, so nothing used a session that should not have been used, but
-- nothing recorded a yes either, and there was nowhere to change one's mind.
--
-- A decision is a row: given, or withdrawn. Append-only, so what a person had
-- agreed to on a given day stays answerable after they change their mind, and
-- the latest row for a session is its standing. A session's improvement use
-- is permitted only while its latest decision is given.
--
-- No foreign key to the session, on purpose. SEC-04's third box: a consent
-- record survives as evidence after the data it governed is deleted. Erasing
-- a practice session (0087) or a person's practice (0088) removes the session
-- and leaves this record, which is what the erasure report already says it
-- keeps.

CREATE TABLE candidate.improvement_consents (
    id              uuid        PRIMARY KEY,
    user_id         uuid        NOT NULL REFERENCES identity.users (id),
    session_id      uuid        NOT NULL,
    decision        text        NOT NULL CHECK (decision IN ('given', 'withdrawn')),
    -- The consent text version the prepare screen showed beside the choice,
    -- so "what did they agree to" resolves to exact words.
    consent_version text        NOT NULL CHECK (length(btrim(consent_version)) > 0),
    recorded_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX improvement_consents_by_session
    ON candidate.improvement_consents (user_id, session_id, recorded_at DESC);

COMMENT ON TABLE candidate.improvement_consents IS
    'Each decision a candidate made about letting a practice session be used '
    'to improve Prepeet: given or withdrawn, append-only, the latest standing. '
    'Kept as evidence after the session itself is erased. SEC-04.';

ALTER TABLE candidate.improvement_consents ENABLE ROW LEVEL SECURITY;
ALTER TABLE candidate.improvement_consents FORCE ROW LEVEL SECURITY;

CREATE POLICY improvement_consents_owner ON candidate.improvement_consents
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

CREATE TRIGGER improvement_consents_no_tenant_context
    BEFORE INSERT OR UPDATE OR DELETE ON candidate.improvement_consents
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_tenant_context();

CREATE FUNCTION candidate.refuse_consent_rewrite()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION
        'candidate.improvement_consents is append-only: a change of mind is a new row';
END $$;

CREATE TRIGGER improvement_consents_append_only
    BEFORE UPDATE OR DELETE ON candidate.improvement_consents
    FOR EACH ROW EXECUTE FUNCTION candidate.refuse_consent_rewrite();

GRANT SELECT, INSERT ON candidate.improvement_consents TO prepeet_app;
-- 0001's default privileges grant UPDATE and DELETE on every module table;
-- an append-only record takes them back rather than relying on the trigger
-- alone.
REVOKE UPDATE, DELETE ON candidate.improvement_consents FROM prepeet_app;
