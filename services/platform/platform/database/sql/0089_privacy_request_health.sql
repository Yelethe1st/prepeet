-- 0089: how the privacy team's queue stands, in counts only.
--
-- DEC-35 left a request able to sit unanswered until somebody happened to
-- run the queue, and DEC-38 left a deletion request the same way. The
-- worker now watches the queue and tells the team (the alert in cmd/worker),
-- and this is what it reads: how many open requests are past their
-- deadline, how many fall due within a week, and how many nobody has
-- started. Counts and nothing else, because the watcher has no reason to
-- know who asked for what; the team reads that through opsctl, as a named
-- operator, audited.
--
-- A SECURITY DEFINER function rather than a policy, because the reader is
-- a process, not a person: the operator policies on these tables admit a
-- named operator, and the watcher is not one. It sees only what this
-- function returns, which carries no identifier at all.
--
-- Implements part of DEC-35 and DEC-38's alerting box.

CREATE FUNCTION privacy.request_health(p_now timestamptz)
RETURNS TABLE (overdue bigint, due_soon bigint, waiting bigint, oldest_overdue_seconds bigint)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_prior text := coalesce(current_setting('app.operator_id', true), '');
BEGIN
    -- The operator policies admit any named operator; this function names
    -- itself one for its own reads and puts back whatever the caller had
    -- before returning, so the caller's transaction neither gains a scope
    -- from calling it nor loses one it already held.
    PERFORM set_config('app.operator_id', '00000000-0000-0000-0000-000000000000', true);
    RETURN QUERY
    WITH open AS (
        SELECT r.id, r.received_at, r.due_at,
               EXISTS (SELECT 1 FROM privacy.data_request_events e WHERE e.request_id = r.id) AS started
        FROM privacy.data_requests r
        WHERE NOT EXISTS (
                SELECT 1 FROM privacy.data_request_events e
                WHERE e.request_id = r.id AND e.state IN ('completed', 'partly_completed', 'refused'))
          AND NOT EXISTS (SELECT 1 FROM privacy.exports x WHERE x.request_id = r.id)
    )
    SELECT count(*) FILTER (WHERE due_at < p_now),
           count(*) FILTER (WHERE due_at >= p_now AND due_at < p_now + interval '7 days'),
           count(*) FILTER (WHERE NOT started),
           coalesce(max(extract(epoch FROM p_now - due_at)) FILTER (WHERE due_at < p_now), 0)::bigint
    FROM open;
    PERFORM set_config('app.operator_id', v_prior, true);
END;
$$;

COMMENT ON FUNCTION privacy.request_health(timestamptz) IS
    'Counts of the privacy queue''s open requests: overdue, due within a week, '
    'and not yet started. No identifiers.';

REVOKE ALL ON FUNCTION privacy.request_health(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION privacy.request_health(timestamptz) TO prepeet_app;
