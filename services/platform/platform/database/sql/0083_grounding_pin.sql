-- 0083: the candidate facts a practice interview was grounded in, pinned.
--
-- Grounding read the candidate's facts from their live profile on every
-- projection, so an edit made mid-interview changed what the interviewer was
-- told about them between one question and the next, and nothing recorded
-- what it had been working from. The job description was already frozen in
-- the session's config; the facts were the one input that moved.
--
-- One row per session, written the first time the interview reads its
-- grounding and never changed after. Two workers reading at once converge on
-- whichever inserted first. A table of its own rather than a control event,
-- because writing an event advances the cursor the projection binds to, and
-- pinning would then make the first proposal of every interview stale.
--
-- It holds a copy of what the candidate's documents said, scoped exactly as
-- the session is and removed with it.
--
-- Implements part of the setup-and-personalization item in the 2026-09-28
-- practice implementation review.

CREATE TABLE interview.grounding_pin (
    session_id   uuid        PRIMARY KEY REFERENCES interview.sessions (id) ON DELETE CASCADE,

    -- The owner columns, mirrored from the session so this table's policies
    -- can be the session's policies, as runtime_snapshot does it.
    candidate_id uuid        NOT NULL REFERENCES identity.users (id),
    tenant_id    uuid        REFERENCES tenancy.tenants (id),

    -- [{"kind", "value", "corrected", "confidence"}], as the interview
    -- grounds on them. An empty array is a pin too: a profile with nothing in
    -- it at the start is the brief, and facts added later are not.
    facts        jsonb       NOT NULL CHECK (jsonb_typeof(facts) = 'array'),

    pinned_at    timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE interview.grounding_pin IS
    'The candidate facts a practice interview was grounded in, frozen the first '
    'time it read them so a profile edit cannot change a running interview''s '
    'brief. Written once per session and never updated.';

ALTER TABLE interview.grounding_pin ENABLE ROW LEVEL SECURITY;
ALTER TABLE interview.grounding_pin FORCE ROW LEVEL SECURITY;

CREATE POLICY grounding_pin_tenant ON interview.grounding_pin
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY grounding_pin_candidate ON interview.grounding_pin
    USING (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- No UPDATE and no DELETE: a pin is written once, and a session's removal
-- cascades.
GRANT SELECT, INSERT ON interview.grounding_pin TO prepeet_app;
