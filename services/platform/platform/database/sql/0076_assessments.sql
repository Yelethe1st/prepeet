-- 0076: the assessor's recommendation, kept apart from the result.
--
-- ADR-0022 makes the band a judgement against published anchors that
-- deterministic code validates and may only lower. That needs the raw
-- recommendation retained separately from the result it produced, for three
-- reasons the evaluation spec names.
--
-- Publication recomputes rather than trusts. The gate re-reads the stored
-- evidence AND the stored assessment and reruns the whole law over both, so
-- a band can only be published when those two together still produce it. A
-- recommendation that lived only inside the result would make that check a
-- comparison of a number with itself.
--
-- Audit reproducibility, not regeneration. A hosted model cannot promise the
-- same bytes twice, so what is promised instead is that the exact accepted
-- output is kept beside the inputs and the publication calculation can be
-- replayed from it. This table is that output.
--
-- Correction and appeal need the human decision, the model's proposal and the
-- evidence to stay three separate records. Collapsing the proposal into the
-- result would leave nobody able to say what was recommended before the law
-- lowered it.
--
-- Replaced wholesale per (session, assessor version), exactly as evidence is:
-- a retried stage converges on identical rows instead of accumulating
-- opinions, and a different assessor version is a different row rather than
-- an edit of somebody else's judgement.

CREATE TABLE evaluation.assessments (
    id                  uuid        PRIMARY KEY,
    session_id          uuid        NOT NULL,
    mode                text        NOT NULL CHECK (mode IN ('practice', 'screening')),
    candidate_id        uuid        NOT NULL,
    tenant_id           uuid        CHECK ((mode = 'practice') = (tenant_id IS NULL)),

    -- Which assessor produced it. Part of the identity, not a label.
    assessor_version    text        NOT NULL,

    -- The accepted structured output, exactly as it arrived and after it
    -- passed validation. Never edited: the law's lowering lives on the
    -- result, so this stays what was actually recommended.
    document            jsonb       NOT NULL,

    -- What produced it. route is what answered, attempted_route the
    -- preferred one where it did not, so a fallback result is legible as a
    -- fallback rather than looking like a first choice.
    route               text        NOT NULL,
    attempted_route     text        NOT NULL DEFAULT '',
    fallback_used       boolean     NOT NULL DEFAULT false,
    failure_class       text        NOT NULL DEFAULT '',
    model_version       text        NOT NULL DEFAULT '',
    prompt_version      text        NOT NULL DEFAULT '',
    policy_version      text        NOT NULL DEFAULT '',

    -- The digest of the evidence set assessed, so a stored assessment can
    -- say which evidence it read rather than being assumed to have read
    -- whatever is there now.
    evidence_digest     text        NOT NULL DEFAULT '',

    created_at          timestamptz NOT NULL DEFAULT now(),

    UNIQUE (session_id, assessor_version)
);

COMMENT ON TABLE evaluation.assessments IS
    'The assessor''s recommendation as it arrived, kept apart from the result '
    'the law derived from it. Replaced wholesale per assessor version so a '
    'retry converges; never edited, because what was recommended before the '
    'law lowered it is a fact an appeal needs.';

CREATE INDEX assessments_by_route
    ON evaluation.assessments (route, assessor_version, fallback_used);

COMMENT ON INDEX evaluation.assessments_by_route IS
    'The fallback rate per route, which is the monitoring signal that says '
    'whether a configured route is actually answering.';

ALTER TABLE evaluation.assessments ENABLE ROW LEVEL SECURITY;
ALTER TABLE evaluation.assessments FORCE ROW LEVEL SECURITY;

CREATE POLICY assessments_tenant ON evaluation.assessments
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY assessments_practice_owner ON evaluation.assessments
    USING (mode = 'practice'
           AND candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (mode = 'practice'
           AND candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

GRANT SELECT, INSERT, DELETE ON evaluation.assessments TO prepeet_app;
