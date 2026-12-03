-- The privacy module's statements. Every one runs inside a transaction the
-- store has scoped: to the person for their own requests, or to a named
-- operator for the queue. The policies in migration 0085 decide what each
-- scope reaches; these statements add no authority of their own.

-- name: InsertRequest :exec
INSERT INTO privacy.data_requests (id, user_id, kind, detail, received_at, due_at)
VALUES ($1, $2, $3, sqlc.narg('detail'), $4, $5);

-- name: RequestsOf :many
-- The person's requests, newest first. RLS limits the rows to their own;
-- the predicate says so as well, so the query means the same thing under
-- an operator's scope.
SELECT id::text AS id, kind, coalesce(detail, '')::text AS detail, received_at, due_at
FROM privacy.data_requests
WHERE user_id = $1
ORDER BY id DESC;

-- name: EventsForRequests :many
-- Progress on a set of requests, oldest first, so the last row per request
-- is its state.
SELECT id::text AS id, request_id::text AS request_id, state, note,
       coalesce(evidence, '')::text AS evidence, recorded_at
FROM privacy.data_request_events
WHERE request_id = ANY(sqlc.arg('request_ids')::uuid[])
ORDER BY recorded_at, id;

-- name: OpenRequests :many
-- The privacy team's queue: every request not yet at an end state, earliest
-- deadline first. Read under an operator's scope.
SELECT r.id::text AS id, r.user_id::text AS user_id, r.kind,
       coalesce(r.detail, '')::text AS detail, r.received_at, r.due_at,
       coalesce((SELECT e.state FROM privacy.data_request_events e
                 WHERE e.request_id = r.id
                 ORDER BY e.recorded_at DESC, e.id DESC LIMIT 1), 'received')::text AS state
FROM privacy.data_requests r
WHERE NOT EXISTS (
    SELECT 1 FROM privacy.data_request_events e
    WHERE e.request_id = r.id AND e.state IN ('completed', 'partly_completed', 'refused'))
  -- An export the platform produced answers its request (migration 0086).
  AND NOT EXISTS (SELECT 1 FROM privacy.exports x WHERE x.request_id = r.id)
ORDER BY r.due_at, r.id;

-- name: RequestExists :one
-- Whether the request is visible to this scope at all.
SELECT EXISTS (SELECT 1 FROM privacy.data_requests WHERE id = $1) AS found;

-- name: LockRequest :exec
-- Serialises two operators recording progress on one request at once, so
-- the end-state rule is checked against the latest state rather than a
-- stale one. An advisory lock rather than SELECT FOR UPDATE, which needs
-- UPDATE privilege the runtime role deliberately does not hold here.
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0));

-- name: LatestState :one
-- An export the platform produced answers the request whatever the events
-- say, so progress cannot be recorded on top of a copy already delivered.
SELECT CASE
    WHEN EXISTS (SELECT 1 FROM privacy.exports x WHERE x.request_id = sqlc.arg('request_id')::uuid) THEN 'completed'
    ELSE coalesce((SELECT e.state FROM privacy.data_request_events e
                   WHERE e.request_id = sqlc.arg('request_id')::uuid
                   ORDER BY e.recorded_at DESC, e.id DESC LIMIT 1), 'received')
END::text AS state;

-- name: InsertEvent :exec
INSERT INTO privacy.data_request_events (id, request_id, state, note, evidence, recorded_by, recorded_at)
VALUES ($1, $2, $3, $4, sqlc.narg('evidence'), $5, $6);

-- name: InsertExport :exec
INSERT INTO privacy.exports (request_id, user_id, body, digest, byte_size, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ExportsFor :many
-- The metadata of the person's copies, never the bodies: a list of requests
-- has no reason to load everybody's whole data to say a copy exists.
SELECT request_id::text AS request_id, digest, byte_size, created_at, expires_at,
       (purged_at IS NOT NULL)::boolean AS purged
FROM privacy.exports
WHERE request_id = ANY(sqlc.arg('request_ids')::uuid[]);

-- name: ExportBody :one
-- One copy, for its person to fetch. RLS limits it to their own.
SELECT body, digest, created_at, expires_at, (purged_at IS NOT NULL)::boolean AS purged
FROM privacy.exports
WHERE request_id = $1 AND user_id = $2;

-- name: PurgeExpiredExports :many
-- Empties every copy past its expiry, returning which, for the operator's
-- record. Never selects a body.
UPDATE privacy.exports
SET body = NULL, purged_at = now()
WHERE purged_at IS NULL AND expires_at < now()
RETURNING request_id::text AS request_id;

-- name: ErasureScope :many
-- What erasing this person's practice would remove and keep (migration 0088).
SELECT area::text AS area, kind::text AS kind, amount::bigint AS amount
FROM privacy.erasure_scope(sqlc.arg('person')::uuid);

-- name: RequestForDeletion :one
-- The request a deletion answers, read under the operator's scope.
SELECT id::text AS id, user_id::text AS user_id, kind
FROM privacy.data_requests WHERE id = $1;

-- name: InsertDeletion :exec
INSERT INTO privacy.deletions (request_id, user_id, plan, planned_by)
VALUES ($1, $2, $3, $4);

-- name: DeletionFor :one
SELECT request_id::text AS request_id, user_id::text AS user_id, plan, planned_by::text AS planned_by,
       planned_at, report, completed_at
FROM privacy.deletions WHERE request_id = $1;

-- name: DeletionSteps :many
SELECT step, detail FROM privacy.deletion_steps WHERE request_id = $1;

-- name: InsertDeletionStep :exec
INSERT INTO privacy.deletion_steps (request_id, step, detail, recorded_by)
VALUES ($1, $2, $3, $4);

-- name: Freeze :exec
INSERT INTO privacy.freezes (user_id, request_id) VALUES ($1, $2)
ON CONFLICT (user_id) DO NOTHING;

-- name: Thaw :exec
DELETE FROM privacy.freezes WHERE user_id = $1;

-- name: ErasePersonPractice :many
SELECT area::text AS area, removed::bigint AS removed
FROM privacy.erase_person_practice(sqlc.arg('person')::uuid);

-- name: CompleteDeletion :exec
UPDATE privacy.deletions SET report = $2, completed_at = now() WHERE request_id = $1;

-- name: RequestHealth :one
-- How the queue stands, in counts only (migration 0089).
SELECT overdue::bigint AS overdue, due_soon::bigint AS due_soon, waiting::bigint AS waiting,
       oldest_overdue_seconds::bigint AS oldest_overdue_seconds
FROM privacy.request_health(sqlc.arg('at')::timestamptz);
