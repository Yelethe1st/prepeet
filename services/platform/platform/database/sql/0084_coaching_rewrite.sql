-- 0084: model-written answer rewrites, one per practice session.
--
-- PRC-02's coaching is derived on every read from the sealed input and the
-- stored evidence, which works because coaching-2 is deterministic. A model's
-- rewrite is not: asked twice it answers twice, differently, so it is asked
-- once and its answer kept. The row is the recommendation as it came back,
-- with every version that produced it. It is never shown as it stands:
-- ValidateCoaching holds each answer to the candidate's own words on every
-- read, and an answer that fails keeps the deterministic rewrite.
--
-- A row with an empty document is an attempt that produced no rewrite, kept
-- so the session records that the stage ran, and why it fell back, rather
-- than looking like a stage that never ran.
--
-- Practice only, by CHECK and by having no tenant policy, as 0041 made
-- articulation: coaching a screening candidate would advantage whoever
-- screened last, and a screening row is a row some future read exposes.
-- Immutable like every other judgment.
--
-- Implements part of PRC-02.

CREATE TABLE evaluation.coaching_rewrite (
    id               uuid        PRIMARY KEY,
    session_id       uuid        NOT NULL UNIQUE,
    mode             text        NOT NULL CHECK (mode = 'practice'),
    candidate_id     uuid        NOT NULL,
    tenant_id        uuid        CHECK (tenant_id IS NULL),

    -- The rewrite document, or {} when no rewrite was made.
    document         jsonb       NOT NULL,

    rewriter_version text        NOT NULL,
    route            text        NOT NULL,
    attempted_route  text        NOT NULL,
    fallback_used    boolean     NOT NULL,
    failure_class    text        NOT NULL,
    model_version    text        NOT NULL,
    prompt_version   text        NOT NULL,
    policy_version   text        NOT NULL,
    input_digest     text        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE evaluation.coaching_rewrite IS
    'A model''s recommended answer rewrites per practice session, with their '
    'provenance. Validated against the candidate''s words on every read; '
    'never shown unvalidated. Practice only. Immutable.';

CREATE OR REPLACE FUNCTION evaluation.refuse_coaching_rewrite_change()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'evaluation.coaching_rewrite is immutable: a new attempt is a new row';
END $$;

CREATE TRIGGER coaching_rewrite_immutable
    BEFORE UPDATE OR DELETE ON evaluation.coaching_rewrite
    FOR EACH ROW EXECUTE FUNCTION evaluation.refuse_coaching_rewrite_change();

ALTER TABLE evaluation.coaching_rewrite ENABLE ROW LEVEL SECURITY;
ALTER TABLE evaluation.coaching_rewrite FORCE ROW LEVEL SECURITY;

CREATE POLICY coaching_rewrite_practice_owner ON evaluation.coaching_rewrite
    USING (mode = 'practice'
           AND candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (mode = 'practice'
           AND candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

GRANT SELECT, INSERT ON evaluation.coaching_rewrite TO prepeet_app;
