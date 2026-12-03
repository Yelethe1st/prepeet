-- 0086: the copy a person asked for, held until it expires.
--
-- SEC-05: an export request is answered with everything held about the
-- person, delivered securely, and expiring. Delivered here means downloaded
-- by the person themselves, through their own signed-in session, from this
-- table: no link that works for whoever holds it, and nothing emailed. It
-- expires because a complete copy of somebody's data is the most sensitive
-- thing this platform holds, and a copy nobody fetches should not outlive
-- the reason it was made.
--
-- One export per request, assembled when the request is filed (DEC-36). The
-- export is the request's answer: a request with an export is completed, and
-- its digest is the evidence the person keeps, so the privacy team does not
-- record progress by hand for a copy the platform produced.
--
-- The body is purged after expiry rather than the row deleted, so "a copy
-- was made on this date and fetched until that one" stays answerable.
--
-- Implements part of SEC-05.

CREATE TABLE privacy.exports (
    request_id  uuid        PRIMARY KEY REFERENCES privacy.data_requests (id),

    -- Repeated from the request, so the policy can key on it without a join
    -- and so a request can never be answered with somebody else's copy.
    user_id     uuid        NOT NULL REFERENCES identity.users (id),

    -- The copy itself, byte for byte as delivered: bytea rather than jsonb,
    -- because jsonb normalises what it stores, and the bytes handed back
    -- must be the bytes the digest below was taken over. Null once purged.
    body        bytea,

    -- sha256 of the body as delivered, so the person can show later exactly
    -- which copy they were given.
    digest      text        NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    byte_size   integer     NOT NULL CHECK (byte_size > 0),

    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    CONSTRAINT exports_expire_after_creation CHECK (expires_at > created_at),

    purged_at   timestamptz,
    CONSTRAINT exports_purged_means_empty CHECK ((purged_at IS NULL) = (body IS NOT NULL))
);

COMMENT ON TABLE privacy.exports IS
    'A person''s copy of their own data, answering one export request. Read '
    'only by that person, until it expires; the body is purged after.';

CREATE INDEX exports_expiry_idx ON privacy.exports (expires_at) WHERE purged_at IS NULL;

-- Only the purge may change a row, and only by emptying it. Anything else
-- would be a copy that no longer matches the digest the person was given.
CREATE FUNCTION privacy.exports_only_purge() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'an export is purged, never deleted'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NEW.request_id <> OLD.request_id OR NEW.user_id <> OLD.user_id
       OR NEW.digest <> OLD.digest OR NEW.byte_size <> OLD.byte_size
       OR NEW.created_at <> OLD.created_at OR NEW.expires_at <> OLD.expires_at
       OR OLD.purged_at IS NOT NULL OR NEW.body IS NOT NULL OR NEW.purged_at IS NULL THEN
        RAISE EXCEPTION 'an export may only be purged, once'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER exports_only_purge
    BEFORE UPDATE OR DELETE ON privacy.exports
    FOR EACH ROW EXECUTE FUNCTION privacy.exports_only_purge();

ALTER TABLE privacy.exports ENABLE ROW LEVEL SECURITY;
ALTER TABLE privacy.exports FORCE ROW LEVEL SECURITY;

-- The person: their own copy, written when they ask for it and read when
-- they fetch it. Under no tenant, like the request it answers.
CREATE POLICY exports_owner ON privacy.exports
    FOR SELECT
    USING (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

CREATE POLICY exports_owner_write ON privacy.exports
    FOR INSERT
    WITH CHECK (user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
                AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL
                AND EXISTS (
                    SELECT 1 FROM privacy.data_requests r
                    WHERE r.id = request_id AND r.user_id = exports.user_id AND r.kind = 'export'));

-- A named operator purges expired copies, and the trigger lets them do
-- nothing else. Row-level security cannot hide a column, so this policy
-- would also admit a read of the body: opsctl's purge never selects it, and
-- a privacy team member already does this work by hand until fulfilment is
-- automated (DEC-35). Separating the two needs a second database role, and
-- is recorded as open in SEC-05's note rather than implied here.
-- Select and update only: an operator never writes a copy for anybody.
CREATE POLICY exports_operator_read ON privacy.exports
    FOR SELECT
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL);

CREATE POLICY exports_operator_purge ON privacy.exports
    FOR UPDATE
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL)
    WITH CHECK (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL);

GRANT SELECT, INSERT, UPDATE ON privacy.exports TO prepeet_app;
GRANT SELECT ON privacy.exports TO prepeet_readonly;
