-- 0075: the operator's read across every session's measurement.
--
-- loop_metrics is scoped per tenant and per candidate, which is right for
-- every reader that exists in a request: a recruiter sees their campaign's
-- interviews and a candidate their own. The rollout's reader is neither. It
-- aggregates counts and durations across the deployment to answer whether the
-- controller's stage should stay where it is, and under the two policies above
-- it read nothing at all, so criterion 20's "monitored with rollback" could
-- not be monitored by the tool built to monitor it.
--
-- A third policy, keyed on an operator identity the tool sets for its own
-- transaction. Read only: the WITH CHECK is false, so an operator's connection
-- can measure and never write. The identity is the same PREPEET_OPERATOR every
-- opsctl action is audited against, so a read across candidates is a read a
-- named person made.
--
-- Implements part of criterion 20 and OPS-03.

CREATE POLICY loop_metrics_operator ON interview.loop_metrics
    FOR SELECT
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL);

COMMENT ON POLICY loop_metrics_operator ON interview.loop_metrics IS
    'The rollout reader aggregates across the deployment under a named operator. Select only.';
