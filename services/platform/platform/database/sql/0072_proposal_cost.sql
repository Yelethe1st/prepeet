-- 0072: what each proposal cost, and what the interview spent in total.
--
-- Criterion 20 names cost among the things that must be monitored, and nothing
-- measured it. The provider reports it on every reply and the agent discarded
-- it one function call after it arrived, because the completion port answered a
-- bare string.
--
-- The consequence is not a missing dashboard. The rollout switches one boundary
-- at a time and compares the controller against the loop it replaces, and cost
-- is one axis that decision turns on. Without a number the comparison is about
-- latency and quality alone, and a controller better on both at four times the
-- price would ship without anybody choosing that.
--
-- On the proposal rather than only on the session, because a total that arrives
-- on its own cannot be attributed. Per proposal it can be read by stage, by
-- route, and by outcome, and the last of those is the measurement a rollout
-- would most easily miss: a refused proposal cost full price. A route whose
-- proposals are refused a third of the time is paying for every one, and
-- counting only the accepted ones would make the worse route look cheaper than
-- the one that gets it right first time.
--
-- Tokens rather than money. A price list belongs to a contract that changes
-- without the interview changing, and a stored currency figure would be wrong
-- the first time a rate moved, silently, for every row already written.
--
-- Nullable with no default. A proposal from before this existed, or from a
-- provider that reports no usage, has no count rather than a count of zero:
-- back-filling zeroes would make an unmeasured interview read as a free one,
-- and free is a number somebody would act on.
--
-- Implements part of ICT-03.

ALTER TABLE interview.proposal_outcome
    ADD COLUMN input_tokens  integer CHECK (input_tokens >= 0),
    ADD COLUMN output_tokens integer CHECK (output_tokens >= 0);

COMMENT ON COLUMN interview.proposal_outcome.input_tokens IS
    'What this proposal cost to produce, refused ones included. A refusal is '
    'not free, and a route judged only on its accepted proposals would look '
    'cheaper the more often it got things wrong.';

ALTER TABLE interview.loop_metrics
    ADD COLUMN input_tokens  integer CHECK (input_tokens >= 0),
    ADD COLUMN output_tokens integer CHECK (output_tokens >= 0);

COMMENT ON COLUMN interview.loop_metrics.input_tokens IS
    'The session total, summed across every proposal including the refused '
    'ones. Null for a session measured before this existed, which is not the '
    'same fact as an interview that spent nothing.';
