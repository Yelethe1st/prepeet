-- 0071: what validation decided about each proposal.
--
-- Its own table, not the control-event timeline, for two reasons that point
-- the same way.
--
-- Mechanically: a control event advances the accepted cursor, and the cursor
-- is the very thing a proposal binds itself to. Recording a judgement there
-- would invalidate the state the model was working from, so every proposal
-- after the first would come back stale for a reason that had nothing to do
-- with the conversation. That was tried, and the tests caught it.
--
-- And by design: the spec keeps transcript segments, corrections, candidate
-- turns, proposals, directives and evaluation evidence apart because they
-- answer different audit questions. "What was said" and "what the controller
-- refused to say" are not the same question, and a reviewer reading the
-- transcript should not have to step over the second to follow the first.
--
-- Codes and identifiers only. The refused words are not here: a prohibited
-- question the validator caught belongs in neither the transcript nor the
-- evidence, and what is worth keeping is that it was caught and why.
--
-- Implements part of ICT-03 and ICT-07.

CREATE TABLE interview.proposal_outcome (
    -- The proposal's own id, so a redelivered proposal judged twice converges
    -- rather than counting twice.
    id            uuid        PRIMARY KEY,
    session_id    uuid        NOT NULL REFERENCES interview.sessions (id) ON DELETE CASCADE,

    candidate_id  uuid        NOT NULL REFERENCES identity.users (id),
    tenant_id     uuid        REFERENCES tenancy.tenants (id),

    action        text        NOT NULL,
    stage_id      text        NOT NULL DEFAULT '',
    result        text        NOT NULL CHECK (result IN (
                                  'accepted', 'accepted_with_safe_normalization',
                                  'refused_terminal', 'refused_stale_recompute')),
    reason_code   text        NOT NULL DEFAULT '',

    -- Which route and model produced it, so a refusal rate is attributable to
    -- the route that earned it rather than to the product in general.
    route         text        NOT NULL DEFAULT '',
    model         text        NOT NULL DEFAULT '',

    judged_at     timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE interview.proposal_outcome IS
    'What validation decided about each proposal: codes, identifiers and the '
    'route that produced it, never the words that were refused. Separate from '
    'the transcript because it answers a different audit question.';

CREATE INDEX proposal_outcome_by_session ON interview.proposal_outcome (session_id, judged_at);

ALTER TABLE interview.proposal_outcome ENABLE ROW LEVEL SECURITY;
ALTER TABLE interview.proposal_outcome FORCE ROW LEVEL SECURITY;

CREATE POLICY proposal_outcome_tenant ON interview.proposal_outcome
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY proposal_outcome_candidate ON interview.proposal_outcome
    USING (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL)
    WITH CHECK (candidate_id = NULLIF(current_setting('app.user_id', true), '')::uuid
           AND NULLIF(current_setting('app.tenant_id', true), '') IS NULL);

-- No UPDATE and no DELETE. A decision about what the interviewer was allowed
-- to say describes a moment that has passed.
GRANT SELECT, INSERT ON interview.proposal_outcome TO prepeet_app;
