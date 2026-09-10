-- 0079: the read ART-09 recorded as having nowhere to run from.
--
-- The feedback table was built with one policy scoped to one candidate, so
-- a query counting rejections across candidates matched zero rows and
-- answered "none" rather than failing. That is worse than no report,
-- because somebody will believe it, and ART-09 said so at the time rather
-- than faking a rates query that could never work.
--
-- The path it named is the one migration 0075 already built for the
-- controller's own measurements: a third policy keyed on an operator
-- identity the reading tool sets for its own transaction, select only, and
-- audited before it opens. A named person reads across candidates, and the
-- audit row says who.
--
-- What this read may see is the shape of the signal and nothing else: a
-- verdict, the artifact digest and policy version that produced the
-- insight, and the dimension. It never joins to a session or a person,
-- because the rate per artifact version is the measurement and an
-- individual rejection says nothing on its own.
--
-- Implements ART-09's third box and part of QUA-06.

CREATE POLICY insight_feedback_operator ON evaluation.insight_feedback
    FOR SELECT
    USING (NULLIF(current_setting('app.operator_id', true), '') IS NOT NULL);

COMMENT ON POLICY insight_feedback_operator ON evaluation.insight_feedback IS
    'The quality read aggregates across candidates under a named operator. '
    'Select only: an operator may measure the coaching and never edit a '
    'verdict somebody gave about it.';
