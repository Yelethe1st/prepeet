-- The session store's queries. sqlc generates the Go beside this file;
-- ADR-0010 records why no SQL lives in Go source.

-- name: InsertSession :exec
INSERT INTO interview.sessions (id, mode, candidate_id, tenant_id, campaign_id, blueprint_id, config,
                                recording_preference, consent_version)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(mode)::text, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, nullif(sqlc.arg(campaign_id)::text, '')::uuid,
        sqlc.arg(blueprint_id)::text, sqlc.arg(config)::jsonb,
        sqlc.arg(recording_preference)::text, sqlc.arg(consent_version)::text);

-- name: GetSession :one
SELECT id::text AS id, mode, candidate_id::text AS candidate_id,
       coalesce(tenant_id::text, '')::text AS tenant_id,
       coalesce(campaign_id::text, '')::text AS campaign_id,
       blueprint_id, config, recording_preference, consent_version,
       connection_epoch, accepted_sequence, state, version,
       coalesce(bundle_ref, '')::text AS bundle_ref,
       coalesce(bundle_digest, '')::text AS bundle_digest,
       coalesce(bundle_revision, 0)::integer AS bundle_revision,
       coalesce(failure_code, '')::text AS failure_code,
       coalesce(timing_policy_version, 0)::integer AS timing_policy_version,
       created_at, state_changed_at,
       practice_captions, practice_push_to_talk, practice_extra_time
FROM interview.sessions
WHERE id = sqlc.arg(id)::uuid;

-- name: TransitionSession :execrows
-- The guards are the aggregate's whole concurrency story. Zero rows means the
-- state or the version the caller read is no longer true, and the caller
-- re-reads to say which; the update never overwrites either silently.
UPDATE interview.sessions
SET state = sqlc.arg(to_state)::text,
    version = version + 1,
    state_changed_at = now(),
    bundle_ref = coalesce(nullif(sqlc.arg(bundle_ref)::text, ''), bundle_ref),
    bundle_digest = coalesce(nullif(sqlc.arg(bundle_digest)::text, ''), bundle_digest),
    bundle_revision = CASE WHEN sqlc.arg(bundle_revision)::integer > 0
                           THEN sqlc.arg(bundle_revision)::integer ELSE bundle_revision END,
    failure_code = nullif(sqlc.arg(failure_code)::text, '')
WHERE id = sqlc.arg(id)::uuid
  AND state = sqlc.arg(from_state)::text
  AND version = sqlc.arg(expected_version)::integer;

-- name: InsertAuditEvent :exec
-- Interview's own audit append, inside the transition's transaction. tenant_id
-- is NULL for practice transitions, where the untenanted-write policy binds
-- the row to the acting user.
INSERT INTO audit.events
    (id, tenant_id, actor_id, actor_type, action, subject_type, subject_id, outcome)
VALUES (sqlc.arg(id)::uuid, nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        sqlc.arg(actor_id)::uuid, sqlc.arg(actor_type)::text, sqlc.arg(action)::text,
        'session', sqlc.arg(session_id)::text, sqlc.arg(outcome)::text);

-- name: InsertSessionBundle :exec
-- Written in the ready transition's transaction: a session marked ready
-- whose bundle failed to persist would pin a digest nothing can resolve.
INSERT INTO interview.session_bundles (session_id, digest, body)
VALUES (sqlc.arg(session_id)::uuid, sqlc.arg(digest)::text, sqlc.arg(body)::jsonb);

-- name: GetSessionBundle :one
-- What review, replay and audit reconstruct a session's configuration from.
SELECT session_id::text AS session_id, digest, body, created_at
FROM interview.session_bundles
WHERE session_id = sqlc.arg(session_id)::uuid;

-- ── RTC-02: attempts, epochs and the control event log.

-- name: SupersedeAttempts :exec
UPDATE interview.attempts SET superseded_at = now()
WHERE session_id = sqlc.arg(session_id)::uuid AND superseded_at IS NULL;

-- name: InsertAttempt :exec
INSERT INTO interview.attempts
    (id, session_id, mode, candidate_id, tenant_id, connection_epoch)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(mode)::text,
        sqlc.arg(candidate_id)::uuid, nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        sqlc.arg(connection_epoch)::integer);

-- name: AdvanceSessionEpoch :execrows
-- Monotonic by guard: an epoch can only go up, and the cursor resets with
-- it because sequence orders within an epoch.
UPDATE interview.sessions
SET connection_epoch = sqlc.arg(epoch)::integer, accepted_sequence = 0
WHERE id = sqlc.arg(id)::uuid AND connection_epoch < sqlc.arg(epoch)::integer;

-- name: InsertControlEvent :exec
INSERT INTO interview.control_events
    (event_id, session_id, mode, candidate_id, tenant_id,
     connection_epoch, sequence, event_type, payload, occurred_at)
VALUES (sqlc.arg(event_id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(mode)::text,
        sqlc.arg(candidate_id)::uuid, nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        sqlc.arg(connection_epoch)::integer, sqlc.arg(sequence)::integer,
        sqlc.arg(event_type)::text, sqlc.arg(payload)::jsonb, sqlc.arg(occurred_at)::timestamptz);

-- name: ControlEventExists :one
SELECT EXISTS (
    SELECT 1 FROM interview.control_events WHERE event_id = sqlc.arg(event_id)::uuid
) AS present;

-- name: StoredSequences :many
-- The contiguity computation's input: which slots this epoch holds.
SELECT sequence FROM interview.control_events
WHERE session_id = sqlc.arg(session_id)::uuid
  AND connection_epoch = sqlc.arg(epoch)::integer
ORDER BY sequence;

-- name: PersistCursor :execrows
-- Guarded by epoch so a cursor from a superseded attempt cannot land after
-- a takeover already moved the session on.
UPDATE interview.sessions
SET accepted_sequence = sqlc.arg(accepted)::integer
WHERE id = sqlc.arg(id)::uuid
  AND connection_epoch = sqlc.arg(epoch)::integer
  AND accepted_sequence < sqlc.arg(accepted)::integer;

-- name: ReplayControlEvents :many
-- The replay read: everything after the cursor, in the one authoritative
-- order. Replaying twice from the same cursor answers identically, which
-- is the property the client rebuilds itself on.
SELECT event_id::text AS event_id, connection_epoch, sequence, event_type,
       payload, occurred_at
FROM interview.control_events
WHERE session_id = sqlc.arg(session_id)::uuid
  AND (connection_epoch, sequence) > (sqlc.arg(after_epoch)::integer, sqlc.arg(after_sequence)::integer)
ORDER BY connection_epoch, sequence;

-- ── SES-04: the seal.

-- name: InsertSeal :exec
INSERT INTO interview.seals
    (session_id, mode, candidate_id, tenant_id, sealed_epoch, sealed_sequence,
     gaps, transcript_digest, bundle_digest, media_status, warnings,
     evaluation_input_digest, sealed_by)
VALUES (sqlc.arg(session_id)::uuid, sqlc.arg(mode)::text, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        sqlc.arg(sealed_epoch)::integer, sqlc.arg(sealed_sequence)::integer,
        sqlc.arg(gaps)::jsonb, sqlc.arg(transcript_digest)::text,
        sqlc.arg(bundle_digest)::text, sqlc.arg(media_status)::text,
        sqlc.arg(warnings)::jsonb, sqlc.arg(evaluation_input_digest)::text,
        sqlc.arg(sealed_by)::text);

-- name: GetSeal :one
SELECT session_id::text AS session_id, sealed_epoch, sealed_sequence,
       gaps, transcript_digest, bundle_digest, media_status, warnings,
       evaluation_input_digest, sealed_by, created_at
FROM interview.seals
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: CurrentTimingPolicy :one
-- The rules in force now: the highest published version. Sessions stamp
-- it at start so later policy changes never rewrite a running session.
SELECT version, reconnect_grace_seconds, max_overrun_seconds
FROM interview.timing_policies
ORDER BY version DESC
LIMIT 1;

-- name: StampTimingPolicy :exec
UPDATE interview.sessions
SET timing_policy_version = sqlc.arg(version)::integer
WHERE id = sqlc.arg(id)::uuid AND timing_policy_version IS NULL;

-- name: ScreeningSessionsForCampaign :many
-- The campaign's interviews as its tenant sees them, one row per session:
-- what the recruiter roster joins onto the invitations, through cmd, and
-- what the review screen resolves a session against. The bundle digest
-- rides along because the review's pinned block names what actually ran.
-- The tenant policy scopes the read; the ordering is creation, never
-- quality.
SELECT id::text AS id, candidate_id::text AS candidate_id, state,
       state_changed_at, bundle_digest
FROM interview.sessions
WHERE campaign_id = sqlc.arg(campaign_id)::uuid
ORDER BY created_at;

-- name: TimingPolicyByVersion :one
-- The rules a running session was stamped with. Resume and grace expiry
-- read this, never the current policy: a policy published mid-session
-- must not shrink or stretch a window the candidate is already inside.
SELECT version, reconnect_grace_seconds, max_overrun_seconds
FROM interview.timing_policies
WHERE version = sqlc.arg(version)::integer;

-- name: InsertMediaTrack :execrows
-- Idempotent per (session, track): a reconnection retrying the start must
-- converge on the one egress already running, never begin a second.
INSERT INTO interview.media_tracks
    (id, session_id, mode, candidate_id, tenant_id, track, storage_key, egress_id)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(mode)::text,
        sqlc.arg(candidate_id)::uuid, nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        sqlc.arg(track)::text, sqlc.arg(storage_key)::text, sqlc.arg(egress_id)::text)
ON CONFLICT (session_id, track) DO NOTHING;

-- name: ClaimMediaTrack :execrows
-- Take the (session, track) slot before any egress is started.
--
-- The claim comes first and the egress id arrives afterwards, which is the
-- opposite of the original order and the reason it had to change: a unique
-- constraint protects the row, not the external side effect, so checking and
-- then calling LiveKit lets two deliveries both call it and only one keep its
-- egress id. The other job records the same participant to the same key and
-- nothing ever stops it.
--
-- The conflict branch takes over a claim that never started, which is what a
-- provider failure leaves behind. Deleting such a row was the first attempt
-- and cannot work here: this table grants no DELETE, and under FORCE row-level
-- security a delete with no matching policy removes nothing and raises
-- nothing, so the claim survived and every retry found the slot taken and
-- started silently nothing at all. Claiming by update needs no new grant and
-- has the same effect.
--
-- Age is what separates an abandoned claim from one still in flight, and
-- leaving it out was a real bug rather than a detail. egress_id is empty for
-- the whole window between taking the claim and recording the id, so a
-- takeover conditioned on emptiness alone fires against a delivery that is
-- mid-call: both callers claimed, both started egress, and two jobs recorded
-- the same participant to the same key. That is exactly the duplicate this
-- query exists to prevent, reintroduced by the branch meant to allow retries.
--
-- stale_after must therefore exceed the time a live attempt can hold an empty
-- claim, which is bounded by the egress call's own 15 second timeout.
-- Production passes minutes; a test passes something small so it can prove the
-- takeover without waiting. created_at is reset on takeover so the new owner
-- gets a full window rather than inheriting the dead one's.
--
-- Zero rows affected means somebody else owns this track and has an egress
-- running. That is an answer, not an error, and the caller must not start one.
INSERT INTO interview.media_tracks
    (id, session_id, mode, candidate_id, tenant_id, track, storage_key, egress_id)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(mode)::text,
        sqlc.arg(candidate_id)::uuid, nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        sqlc.arg(track)::text, sqlc.arg(storage_key)::text, '')
ON CONFLICT (session_id, track) DO UPDATE
    SET storage_key = excluded.storage_key,
        created_at  = now()
    WHERE interview.media_tracks.egress_id = ''
      AND interview.media_tracks.created_at < now() - sqlc.arg(stale_after)::interval;

-- name: RecordTrackEgress :execrows
-- Attach the egress id to a claim this caller owns.
--
-- Only while the id is still empty, so a caller that lost its claim cannot
-- overwrite the winner's egress id and orphan its job.
UPDATE interview.media_tracks
SET egress_id = sqlc.arg(egress_id)::text
WHERE session_id = sqlc.arg(session_id)::uuid
  AND track = sqlc.arg(track)::text
  AND egress_id = '';

-- name: ListMediaTracks :many
SELECT id::text AS id, track, storage_key, egress_id, state, digest,
       size_bytes, created_at, resolved_at
FROM interview.media_tracks
WHERE session_id = sqlc.arg(session_id)::uuid
ORDER BY track;

-- name: ResolveMediaTrack :execrows
-- One-way: only a recording row resolves, to finalized or missing, once.
UPDATE interview.media_tracks
SET state = sqlc.arg(state)::text,
    digest = sqlc.arg(digest)::text,
    size_bytes = sqlc.arg(size_bytes)::bigint,
    resolved_at = now()
WHERE session_id = sqlc.arg(session_id)::uuid
  AND track = sqlc.arg(track)::text
  AND state = 'recording';

-- name: ListSessions :many
-- The owner's history, newest first. RLS scopes the rows; the ORDER is
-- the only policy here.
SELECT id::text AS id, mode, candidate_id::text AS candidate_id,
       coalesce(tenant_id::text, '')::text AS tenant_id,
       coalesce(campaign_id::text, '')::text AS campaign_id,
       blueprint_id, config, recording_preference, consent_version,
       connection_epoch, accepted_sequence, state, version,
       coalesce(bundle_ref, '')::text AS bundle_ref,
       coalesce(bundle_digest, '')::text AS bundle_digest,
       coalesce(bundle_revision, 0)::integer AS bundle_revision,
       coalesce(failure_code, '')::text AS failure_code,
       coalesce(timing_policy_version, 0)::integer AS timing_policy_version,
       created_at, state_changed_at,
       practice_captions, practice_push_to_talk, practice_extra_time
FROM interview.sessions
ORDER BY created_at DESC;

-- name: InsertRedo :exec
INSERT INTO interview.redos (parent_session_id, sequence, redo_session_id, mode, candidate_id)
VALUES (sqlc.arg(parent_session_id)::uuid, sqlc.arg(sequence)::integer,
        sqlc.arg(redo_session_id)::uuid, 'practice', sqlc.arg(candidate_id)::uuid);

-- name: ListRedos :many
SELECT sequence, redo_session_id::text AS redo_session_id, created_at
FROM interview.redos
WHERE parent_session_id = sqlc.arg(parent_session_id)::uuid
ORDER BY sequence;

-- name: ReleaseMediaClaim :execrows
-- Give up a claim this caller took and could not use.
--
-- Ages the row out rather than deleting it, because this table grants no
-- DELETE and under FORCE row-level security a delete with no matching policy
-- removes nothing and raises nothing. The next attempt then sees a claim past
-- any staleness window and adopts it immediately.
--
-- Only while the egress id is empty, so this can never orphan a running job:
-- a caller that lost the race and is releasing what it thinks is its own claim
-- cannot age out the winner's.
UPDATE interview.media_tracks
SET created_at = 'epoch'::timestamptz
WHERE session_id = sqlc.arg(session_id)::uuid
  AND track = sqlc.arg(track)::text
  AND egress_id = '';

-- name: ScreeningSessionForCandidate :one
-- The candidate's screening session for one campaign, read as the candidate
-- through the screening-owner policy. It answers the accommodation request's
-- phase question, "where is my interview", for a candidate who may not yet have
-- a session at all: no row means no session, which is the earliest phase.
SELECT id::text AS id, state
FROM interview.sessions
WHERE campaign_id = sqlc.arg(campaign_id)::uuid
  AND candidate_id = sqlc.arg(candidate_id)::uuid
  AND mode = 'screening'
ORDER BY created_at DESC
LIMIT 1;

-- name: InsertInterruption :exec
-- Records one interruption. Append-only: a later interruption is a new row.
INSERT INTO interview.interruption
    (id, session_id, candidate_id, tenant_id, cause, duration_seconds, connection_epoch)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, sqlc.arg(cause)::text,
        sqlc.arg(duration_seconds)::integer, sqlc.arg(connection_epoch)::integer);

-- name: InterruptionsForSession :many
-- The interruptions a session suffered, oldest first, read by whoever may read
-- the session through the table's own policies.
SELECT id::text AS id, cause, occurred_at, duration_seconds, connection_epoch
FROM interview.interruption
WHERE session_id = sqlc.arg(session_id)::uuid
ORDER BY occurred_at;

-- name: UpsertRuntimeSnapshot :exec
-- Replaced in place, never appended to. Snapshot history would be a second
-- record of the interview to disagree with the events; if a snapshot is
-- wrong the answer is the event stream, not an older snapshot.
INSERT INTO interview.runtime_snapshot
    (session_id, candidate_id, tenant_id, schema_version, bundle_digest,
     folded_cursor, state, state_digest)
VALUES (sqlc.arg(session_id)::uuid, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, sqlc.arg(schema_version)::text,
        sqlc.arg(bundle_digest)::text, sqlc.arg(folded_cursor)::int,
        sqlc.arg(state)::jsonb, sqlc.arg(state_digest)::text)
ON CONFLICT (session_id) DO UPDATE SET
    schema_version = excluded.schema_version,
    bundle_digest  = excluded.bundle_digest,
    folded_cursor  = excluded.folded_cursor,
    state          = excluded.state,
    state_digest   = excluded.state_digest,
    written_at     = now();

-- name: GetRuntimeSnapshot :one
-- What a resuming worker reads before deciding whether to trust it.
SELECT session_id::text AS session_id, schema_version, bundle_digest,
       folded_cursor, state, state_digest, written_at
FROM interview.runtime_snapshot
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: LockDirectiveWrites :exec
-- Serialises directive writes for one session until the transaction ends.
-- InsertDirective's ON CONFLICT arbitrates on the id alone, and the table has
-- a second unique index, directive_one_in_flight; two transactions inserting
-- the same proposal can each wait on the other's entry in the other index, and
-- PostgreSQL resolves that as a deadlock rather than as a conflict. One
-- interviewer writes to a session at a time, so the lock costs nothing in the
-- ordinary case. 66 is this lock's own seed, after migration 0066, so it
-- cannot share a key with another advisory lock on the same id.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(session_id)::text, 66));

-- name: InsertDirective :one
-- Committed before synthesis begins. The proposal id is the key, so a
-- redelivered proposal lands on the row it already wrote rather than
-- authorizing the same question a second time; the existing row comes back
-- so the caller can see what it already owes.
INSERT INTO interview.directive
    (id, session_id, candidate_id, tenant_id, connection_epoch, based_on_cursor,
     acted_on_digest, action, stage_id, topic_id, content, reason_code,
     route, model, model_revision, prompt_version, policy_version)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, sqlc.arg(connection_epoch)::int,
        sqlc.arg(based_on_cursor)::int, sqlc.arg(acted_on_digest)::text,
        sqlc.arg(action)::text, sqlc.arg(stage_id)::text,
        sqlc.arg(topic_id)::text, sqlc.arg(content)::text, sqlc.arg(reason_code)::text,
        sqlc.arg(route)::text, sqlc.arg(model)::text, sqlc.arg(model_revision)::text,
        sqlc.arg(prompt_version)::text, sqlc.arg(policy_version)::text)
ON CONFLICT (id) DO UPDATE SET id = interview.directive.id
RETURNING id::text AS id, session_id::text AS session_id, connection_epoch, based_on_cursor,
          acted_on_digest, action, stage_id, topic_id, content, reason_code, status,
          spoken_text, accepted_at, speech_started_at, speech_ended_at;

-- name: GetDirectiveInFlight :one
-- What a resuming worker owes: the one directive accepted or being spoken.
-- The partial unique index guarantees there is at most one.
SELECT id::text AS id, session_id::text AS session_id, connection_epoch, based_on_cursor,
       acted_on_digest, action, stage_id, topic_id, content, reason_code, status,
       spoken_text, accepted_at, speech_started_at, speech_ended_at
FROM interview.directive
WHERE session_id = sqlc.arg(session_id)::uuid
  AND status IN ('accepted', 'speaking');

-- name: ClaimDirectiveForSpeech :one
-- The claim that makes a redelivered directive spoken once: only a directive
-- still 'accepted' moves to 'speaking', so a second worker arriving while the
-- first is mid-sentence changes nothing and is told so by the zero rows.
UPDATE interview.directive
SET status = 'speaking', speech_started_at = now()
WHERE id = sqlc.arg(id)::uuid AND status = 'accepted'
RETURNING id::text AS id, session_id::text AS session_id, connection_epoch, based_on_cursor,
          acted_on_digest, action, stage_id, topic_id, content, reason_code, status,
          spoken_text, accepted_at, speech_started_at, speech_ended_at;

-- name: FinishDirective :execrows
-- What the candidate actually heard, and how the speech ended. Only a
-- directive being spoken can finish, so a stray completion for one already
-- finished affects nothing.
UPDATE interview.directive
SET status = sqlc.arg(status)::text, spoken_text = sqlc.arg(spoken_text)::text,
    speech_ended_at = now()
WHERE id = sqlc.arg(id)::uuid AND status = 'speaking';

-- name: SupersedeDirective :execrows
-- A directive the world moved past before it was spoken. Only one not yet
-- being spoken can be superseded: taking back words already in the
-- candidate's ears is not something the record may claim. No speech times
-- are stamped, because there was no speech.
UPDATE interview.directive
SET status = 'superseded'
WHERE id = sqlc.arg(id)::uuid AND status = 'accepted';

-- name: InsertLoopMetrics :exec
-- Written once at seal, from events the session already holds. A conflict
-- means the session was measured already, which for a retried completion is
-- the outcome it wanted.
INSERT INTO interview.loop_metrics
    (session_id, candidate_id, tenant_id, mode, shape, plan_reference, plan_digest,
     model_version, sealed_by, questions_asked, candidate_turns,
     candidate_final_segments, fallback_questions, interruptions, active_seconds,
     decisions_measured, median_decision_ms, slowest_decision_ms, model_end_did_not_seal)
VALUES (sqlc.arg(session_id)::uuid, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, sqlc.arg(mode)::text,
        sqlc.arg(shape)::text, sqlc.arg(plan_reference)::text, sqlc.arg(plan_digest)::text,
        sqlc.arg(model_version)::text, sqlc.arg(sealed_by)::text,
        sqlc.arg(questions_asked)::int, sqlc.arg(candidate_turns)::int,
        sqlc.arg(candidate_final_segments)::int, sqlc.arg(fallback_questions)::int,
        sqlc.arg(interruptions)::int, sqlc.arg(active_seconds)::int,
        sqlc.arg(decisions_measured)::int, sqlc.arg(median_decision_ms)::bigint,
        sqlc.arg(slowest_decision_ms)::bigint, sqlc.arg(model_end_did_not_seal)::boolean)
ON CONFLICT (session_id) DO NOTHING;

-- name: GetLoopMetrics :one
-- One session's measurement, for the rollout comparison and for a person
-- asking why an interview went the way it did.
SELECT session_id::text AS session_id, mode, shape, plan_reference, plan_digest,
       model_version, sealed_by, questions_asked, candidate_turns,
       candidate_final_segments, fallback_questions, interruptions, active_seconds,
       decisions_measured, median_decision_ms, slowest_decision_ms,
       model_end_did_not_seal,
       -- Nullable: a session measured before the quality line existed keeps
       -- its counts and has none of these, which reads as absent rather than
       -- as a perfect run.
       coalesce(proposals_judged, 0)::int AS proposals_judged,
       coalesce(proposals_accepted, 0)::int AS proposals_accepted,
       coalesce(proposals_stale, 0)::int AS proposals_stale,
       coalesce(proposals_refused, 0)::int AS proposals_refused,
       coalesce(turns_closed_by_silence, 0)::int AS turns_closed_by_silence,
       coalesce(turns_closed_by_explicit_end, 0)::int AS turns_closed_by_explicit_end,
       coalesce(barge_ins, 0)::int AS barge_ins,
       coalesce(reconnections, 0)::int AS reconnections,
       coalesce(overran_target_seconds, 0)::int AS overran_target_seconds,
       coalesce(closing_reserve_breach, false)::boolean AS closing_reserve_breach,
       coalesce(corrections_after_action, 0)::int AS corrections_after_action,
       input_tokens, output_tokens,
       coalesce(proposals_with_unknown_usage, 0)::int AS proposals_with_unknown_usage,
       turn_steps,
       semantic_close,
       prompt_cache,
       speculation,
       refusal_recovery,
       measured_at
FROM interview.loop_metrics
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordLoopQuality :exec
-- The controller's own quality for one session, beside the counts already
-- measured. A separate statement rather than more columns on the insert,
-- because a session measured before this existed keeps its row and simply
-- has no quality line: back-filling zeroes would read as a perfect run.
UPDATE interview.loop_metrics
SET proposals_judged = sqlc.arg(proposals_judged)::int,
    proposals_accepted = sqlc.arg(proposals_accepted)::int,
    proposals_stale = sqlc.arg(proposals_stale)::int,
    proposals_refused = sqlc.arg(proposals_refused)::int,
    turns_closed_by_silence = sqlc.arg(turns_closed_by_silence)::int,
    turns_closed_by_explicit_end = sqlc.arg(turns_closed_by_explicit_end)::int,
    barge_ins = sqlc.arg(barge_ins)::int,
    reconnections = sqlc.arg(reconnections)::int,
    overran_target_seconds = sqlc.arg(overran_target_seconds)::int,
    closing_reserve_breach = sqlc.arg(closing_reserve_breach)::boolean,
    corrections_after_action = sqlc.arg(corrections_after_action)::int,
    -- Nullable through, so an interview no provider reported on keeps no
    -- total rather than acquiring a total of zero.
    input_tokens = sqlc.narg(input_tokens)::int,
    output_tokens = sqlc.narg(output_tokens)::int,
    proposals_with_unknown_usage = sqlc.arg(proposals_with_unknown_usage)::int
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordProposalOutcome :exec
-- Written for every judged proposal, accepted or not. Keyed on the proposal's
-- own id so a redelivered one converges rather than counting twice.
INSERT INTO interview.proposal_outcome
    (id, session_id, candidate_id, tenant_id, action, stage_id, result, reason_code,
     route, model, input_tokens, output_tokens, admitted_by)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(session_id)::uuid, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, sqlc.arg(action)::text,
        sqlc.arg(stage_id)::text, sqlc.arg(result)::text, sqlc.arg(reason_code)::text,
        sqlc.arg(route)::text, sqlc.arg(model)::text,
        sqlc.narg(input_tokens)::int, sqlc.narg(output_tokens)::int,
        nullif(sqlc.arg(admitted_by)::text, ''))
ON CONFLICT (id) DO NOTHING;

-- name: ProposalOutcomesFor :many
-- Every judgement for one session, for the measurement written at seal. The
-- counts come back nullable and are not coalesced: a provider that reported
-- nothing is a different fact from one that reported zero, and collapsing the
-- two makes the route nobody can account for look like the cheapest available.
SELECT result, reason_code, route, input_tokens, output_tokens
FROM interview.proposal_outcome
WHERE session_id = sqlc.arg(session_id)::uuid
ORDER BY judged_at;

-- name: AbandonStaleSpeech :execrows
-- Speech a worker started and never finished. A directive stays 'speaking'
-- forever if the process speaking it dies, and while it does no new directive
-- can be accepted and no new worker can claim it: the interview is deadlocked
-- on a promise nobody is keeping. Past the bound, the speech is recorded as
-- interrupted with nothing known about what was heard, which is the honest
-- record - the empty spoken_text says "unknown", where an invented one would
-- say something false with confidence.
UPDATE interview.directive
SET status = 'interrupted', spoken_text = '', speech_ended_at = now()
WHERE session_id = sqlc.arg(session_id)::uuid
  AND status = 'speaking'
  AND speech_started_at < now() - make_interval(secs => sqlc.arg(older_than_seconds)::int);

-- name: SessionDirectives :many
-- Every directive a session accepted, for the measures that compare what the
-- interviewer said with what it was authorized to say.
SELECT id::text AS id, session_id::text AS session_id, connection_epoch, based_on_cursor,
       acted_on_digest, action, stage_id, topic_id, content, reason_code, status,
       spoken_text, accepted_at, speech_started_at, speech_ended_at
FROM interview.directive
WHERE session_id = sqlc.arg(session_id)::uuid
ORDER BY accepted_at;

-- name: RecordLoopOutcomes :exec
-- The measures 0074 added, written beside the counts and the quality line by
-- the same completion. Nullable through, so a session measured before these
-- existed keeps none of them rather than acquiring zeroes.
UPDATE interview.loop_metrics
SET required_items = sqlc.arg(required_items)::int,
    required_reached = sqlc.arg(required_reached)::int,
    closed_by_time = sqlc.arg(closed_by_time)::int,
    reconstructions = sqlc.arg(reconstructions)::int,
    route_fallbacks = sqlc.arg(route_fallbacks)::int,
    skipped_disclosures = sqlc.arg(skipped_disclosures)::int,
    duplicate_spoken_questions = sqlc.arg(duplicate_spoken_questions)::int,
    unapproved_spoken_questions = sqlc.arg(unapproved_spoken_questions)::int,
    objective_breaches = sqlc.arg(objective_breaches)::jsonb
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordTurnSteps :exec
-- Where each reply's time went (ICT-16), written beside the other measures by
-- the same completion. Separate, and only when there is something to write,
-- so a session whose agent recorded no timings keeps a null rather than an
-- empty object that would read as measured.
UPDATE interview.loop_metrics
SET turn_steps = sqlc.arg(turn_steps)::jsonb
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordSemanticClose :exec
-- How the semantic close behaved (ICT-18), written only when the classifier
-- acted, so every other session keeps a null rather than a row of zeroes.
UPDATE interview.loop_metrics
SET semantic_close = sqlc.arg(semantic_close)::jsonb
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordPromptCache :exec
-- What the prompt cache served the interviewer (ICT-20), written only when a
-- reply reported a count, so every other session keeps a null.
UPDATE interview.loop_metrics
SET prompt_cache = sqlc.arg(prompt_cache)::jsonb
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordRefusalRecovery :exec
-- How recoveries after two refusals fared (ADR-0030), written only when one
-- was proposed, so every other session keeps a null.
UPDATE interview.loop_metrics
SET refusal_recovery = sqlc.arg(refusal_recovery)::jsonb
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: RecordSpeculation :exec
-- How speculation fared (ICT-19), written only when a speculation started,
-- so every other session keeps a null.
UPDATE interview.loop_metrics
SET speculation = sqlc.arg(speculation)::jsonb
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: LoopMetricsSince :many
-- Every measured session since a moment, for the rollout's reader. No tenant
-- scope: the reader is an operator's tool that aggregates across the
-- deployment and names no candidate, and it runs under the operator role.
SELECT session_id::text AS session_id, mode, shape, model_version, sealed_by,
       questions_asked, candidate_turns, fallback_questions, interruptions, active_seconds,
       decisions_measured, median_decision_ms, slowest_decision_ms,
       coalesce(proposals_judged, 0)::int AS proposals_judged,
       coalesce(proposals_accepted, 0)::int AS proposals_accepted,
       coalesce(proposals_stale, 0)::int AS proposals_stale,
       coalesce(proposals_refused, 0)::int AS proposals_refused,
       coalesce(turns_closed_by_explicit_end, 0)::int AS turns_closed_by_explicit_end,
       coalesce(barge_ins, 0)::int AS barge_ins,
       coalesce(reconnections, 0)::int AS reconnections,
       coalesce(overran_target_seconds, 0)::int AS overran_target_seconds,
       coalesce(closing_reserve_breach, false)::boolean AS closing_reserve_breach,
       coalesce(corrections_after_action, 0)::int AS corrections_after_action,
       input_tokens, output_tokens,
       coalesce(proposals_with_unknown_usage, 0)::int AS proposals_with_unknown_usage,
       required_items, required_reached, closed_by_time, reconstructions, route_fallbacks,
       skipped_disclosures, duplicate_spoken_questions, unapproved_spoken_questions,
       objective_breaches, measured_at
FROM interview.loop_metrics
WHERE measured_at >= sqlc.arg(since)::timestamptz
ORDER BY measured_at;

-- name: PinGrounding :exec
-- Written once. A second writer, a restarted worker racing the one it
-- replaced, leaves the first pin standing and reads it back.
INSERT INTO interview.grounding_pin (session_id, candidate_id, tenant_id, facts)
VALUES (sqlc.arg(session_id)::uuid, sqlc.arg(candidate_id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid, sqlc.arg(facts)::jsonb)
ON CONFLICT (session_id) DO NOTHING;

-- name: GetGroundingPin :one
SELECT facts FROM interview.grounding_pin
WHERE session_id = sqlc.arg(session_id)::uuid;

-- name: ErasePracticeSession :many
-- One practice session of the calling candidate, its retakes and all that
-- was derived from them, through the one function that may remove them
-- (migration 0087). The caller's transaction carries the candidate's scope,
-- which is the function's authority.
SELECT area::text AS area, removed::bigint AS removed, session_ids::uuid[] AS session_ids
FROM interview.erase_practice_session(sqlc.arg('session_id')::uuid);

-- name: RecordAdjustments :execrows
-- The prepare screen's accessibility choices, onto a practice session that
-- is still ready. Zero rows means the session is not visible to this scope,
-- not practice, or already past ready; the store re-reads to say which.
UPDATE interview.sessions
SET practice_captions = sqlc.arg(captions)::boolean,
    practice_push_to_talk = sqlc.arg(push_to_talk)::boolean,
    practice_extra_time = sqlc.arg(extra_time)::boolean
WHERE id = sqlc.arg(id)::uuid AND mode = 'practice' AND state = 'ready';

-- name: LatestDegradation :one
-- The last health reading the browser recorded at or before a cursor
-- (RTC-07). Only the interviewer's presence is read from it: whether the
-- candidate was talking to nobody when they ended the interview.
SELECT coalesce(payload->>'interviewer', '')::text AS interviewer
FROM interview.control_events
WHERE session_id = sqlc.arg(session_id)::uuid
  AND event_type = 'connection.degraded'
  AND (connection_epoch, sequence) <= (sqlc.arg(epoch)::integer, sqlc.arg(sequence)::integer)
ORDER BY connection_epoch DESC, sequence DESC
LIMIT 1;
