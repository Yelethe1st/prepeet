-- The profile's queries. sqlc generates the Go beside this file; ADR-0010
-- records why no SQL lives in Go source.

-- name: GetProfile :one
SELECT user_id::text AS user_id, disciplines, target_roles,
       coalesce(seniority, '')::text AS seniority,
       coalesce(career_context, '')::text AS career_context,
       coalesce(default_duration_minutes, 0)::integer AS default_duration_minutes,
       coalesce(default_style, '')::text AS default_style,
       coalesce(default_pressure, '')::text AS default_pressure,
       extended_time, captions, reduced_motion,
       coalesce(accessibility_notes, '')::text AS accessibility_notes,
       notify_product_updates, notify_practice_reminders, notify_results,
       coalesce(quiet_hours_start_minute, -1)::integer AS quiet_hours_start_minute,
       coalesce(quiet_hours_end_minute, -1)::integer AS quiet_hours_end_minute,
       time_zone,
       created_at, updated_at
FROM candidate.profiles
WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: NotificationPreferences :one
-- What one candidate has said about being contacted, and where they are.
--
-- Its own query rather than the whole profile, because the worker reads it
-- for one decision and has no business seeing somebody's career context to
-- make it. Every contact flag rides along: the answer is a whole Profile,
-- and a flag missing here would read as "do not contact".
SELECT notify_results,
       notify_practice_reminders,
       coalesce(quiet_hours_start_minute, -1)::integer AS quiet_hours_start_minute,
       coalesce(quiet_hours_end_minute, -1)::integer AS quiet_hours_end_minute,
       time_zone
FROM candidate.profiles
WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: UpsertProfile :exec
-- One statement for create and update, because the row's existence is an
-- implementation detail: a candidate who never saved has the empty profile,
-- and their first save is not a different operation from their tenth.
INSERT INTO candidate.profiles
    (user_id, disciplines, target_roles, seniority, career_context,
     default_duration_minutes, default_style, default_pressure,
     extended_time, captions, reduced_motion, accessibility_notes,
     notify_product_updates, notify_practice_reminders, notify_results,
     quiet_hours_start_minute, quiet_hours_end_minute, time_zone)
VALUES (sqlc.arg(user_id)::uuid, sqlc.arg(disciplines)::text[], sqlc.arg(target_roles)::text[],
        nullif(sqlc.arg(seniority)::text, ''), nullif(sqlc.arg(career_context)::text, ''),
        nullif(sqlc.arg(default_duration_minutes)::integer, 0),
        nullif(sqlc.arg(default_style)::text, ''), nullif(sqlc.arg(default_pressure)::text, ''),
        sqlc.arg(extended_time)::boolean, sqlc.arg(captions)::boolean,
        sqlc.arg(reduced_motion)::boolean, nullif(sqlc.arg(accessibility_notes)::text, ''),
        sqlc.arg(notify_product_updates)::boolean, sqlc.arg(notify_practice_reminders)::boolean,
        sqlc.arg(notify_results)::boolean,
        -- Minus one is the wire's "unset", because a nullable integer
        -- argument through sqlc is a pointer at every call site and this
        -- value is never a real minute.
        nullif(sqlc.arg(quiet_hours_start_minute)::integer, -1),
        nullif(sqlc.arg(quiet_hours_end_minute)::integer, -1),
        sqlc.arg(time_zone)::text)
ON CONFLICT (user_id) DO UPDATE SET
    disciplines = excluded.disciplines,
    target_roles = excluded.target_roles,
    seniority = excluded.seniority,
    career_context = excluded.career_context,
    default_duration_minutes = excluded.default_duration_minutes,
    default_style = excluded.default_style,
    default_pressure = excluded.default_pressure,
    extended_time = excluded.extended_time,
    captions = excluded.captions,
    reduced_motion = excluded.reduced_motion,
    accessibility_notes = excluded.accessibility_notes,
    notify_product_updates = excluded.notify_product_updates,
    notify_practice_reminders = excluded.notify_practice_reminders,
    notify_results = excluded.notify_results,
    quiet_hours_start_minute = excluded.quiet_hours_start_minute,
    quiet_hours_end_minute = excluded.quiet_hours_end_minute,
    time_zone = excluded.time_zone,
    updated_at = now();

-- name: NextDocumentVersion :one
-- The next version for one person's document kind, computed under the row
-- lock of the aggregate's own scope so two concurrent uploads cannot both be
-- version 3. Absence is version 1.
SELECT coalesce(max(version), 0)::integer + 1 AS next_version
FROM candidate.documents
WHERE user_id = sqlc.arg(user_id)::uuid AND kind = sqlc.arg(kind)::text;

-- name: InsertDocument :exec
INSERT INTO candidate.documents
    (id, user_id, kind, version, storage_key, media_type, size_bytes, upload_id)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(kind)::text,
        sqlc.arg(version)::integer, sqlc.arg(storage_key)::text,
        sqlc.arg(media_type)::text, sqlc.arg(size_bytes)::bigint,
        sqlc.arg(upload_id)::text);

-- name: GetDocument :one
SELECT id::text AS id, user_id::text AS user_id, kind, version, storage_key,
       media_type, size_bytes, state,
       coalesce(upload_id, '')::text AS upload_id,
       coalesce(sha256, '')::text AS sha256,
       extraction_state, created_at, stored_at, deleted_at
FROM candidate.documents
WHERE id = sqlc.arg(id)::uuid;

-- name: ListDocuments :many
-- Every version, newest first: the history PRO-02 requires, states included,
-- so a stuck upload is visible beside the version that superseded it.
SELECT id::text AS id, user_id::text AS user_id, kind, version, storage_key,
       media_type, size_bytes, state,
       coalesce(upload_id, '')::text AS upload_id,
       coalesce(sha256, '')::text AS sha256,
       extraction_state, created_at, stored_at, deleted_at
FROM candidate.documents
WHERE user_id = sqlc.arg(user_id)::uuid AND kind = sqlc.arg(kind)::text
ORDER BY version DESC;

-- name: MarkDocumentStored :execrows
-- Guarded on the uploading state, so completing twice - or completing an
-- aborted upload - loses on rows affected rather than rewriting history.
-- Storing also queues extraction: pending is set here, in the same statement
-- that records the digest, so there is no stored document whose extraction
-- state nobody decided.
UPDATE candidate.documents
SET state = 'stored', sha256 = sqlc.arg(sha256)::text,
    size_bytes = sqlc.arg(size_bytes)::bigint, stored_at = now(), upload_id = NULL,
    extraction_state = 'pending'
WHERE id = sqlc.arg(id)::uuid AND state = 'uploading';

-- name: MarkDocumentFailed :execrows
UPDATE candidate.documents
SET state = 'failed', upload_id = NULL
WHERE id = sqlc.arg(id)::uuid AND state = 'uploading';

-- name: MarkDocumentDeleted :execrows
-- The row survives its object: the digest record is what a composed bundle
-- pinned, and destroying it would leave a session's provenance unanswerable.
UPDATE candidate.documents
SET state = 'deleted', deleted_at = now()
WHERE id = sqlc.arg(id)::uuid AND state = 'stored';

-- name: SetDocumentExtractionState :execrows
-- Moves extraction to its outcome. The guard admits pending - the normal
-- path - and the target state itself, so a workflow activity replayed after
-- its commit lands on success rather than on a refusal it must special-case.
UPDATE candidate.documents
SET extraction_state = sqlc.arg(state)::text
WHERE id = sqlc.arg(id)::uuid
  AND extraction_state IN ('pending', sqlc.arg(state)::text);

-- name: DeleteProposedFacts :exec
-- The idempotency half of storing an extraction: proposals for this document
-- are replaced wholesale, so a replayed StoreFacts converges instead of
-- duplicating. Rows the candidate has already acted on keep their status and
-- are left alone.
DELETE FROM candidate.extracted_facts
WHERE document_id = sqlc.arg(document_id)::uuid AND status = 'proposed';

-- name: InsertFact :exec
INSERT INTO candidate.extracted_facts
    (id, user_id, document_id, kind, value, span_start, span_end,
     confidence, extractor_version)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(document_id)::uuid,
        sqlc.arg(kind)::text, sqlc.arg(value)::jsonb,
        sqlc.arg(span_start)::integer, sqlc.arg(span_end)::integer,
        sqlc.arg(confidence)::float8, sqlc.arg(extractor_version)::text);

-- name: ListFactsByDocument :many
-- In span order, because the facts are read beside the document they came
-- from and the span is the join.
SELECT id::text AS id, document_id::text AS document_id, kind, value,
       coalesce(corrected_value, 'null'::jsonb) AS corrected_value,
       span_start, span_end, confidence::float8 AS confidence,
       extractor_version, status, created_at, reviewed_at
FROM candidate.extracted_facts
WHERE document_id = sqlc.arg(document_id)::uuid
ORDER BY span_start, span_end, kind;

-- name: ReviewFact :one
-- The candidate's move on one fact, in one statement. The extracted value is
-- untouched by construction - only status, corrected_value and reviewed_at
-- change - and the correction is cleared on any move away from corrected, so
-- the CHECK that a status and its correction agree can never be argued with.
UPDATE candidate.extracted_facts
SET status = sqlc.arg(status)::text,
    corrected_value = CASE WHEN sqlc.arg(status)::text = 'corrected'
                           THEN sqlc.arg(corrected_value)::jsonb ELSE NULL END,
    reviewed_at = now()
WHERE id = sqlc.arg(id)::uuid
RETURNING id::text AS id, document_id::text AS document_id, kind, value,
       coalesce(corrected_value, 'null'::jsonb) AS corrected_value,
       span_start, span_end, confidence::float8 AS confidence,
       extractor_version, status, created_at, reviewed_at;

-- name: ListEffectiveFacts :many
-- What downstream consumers read: the correction where one exists, the
-- extraction otherwise, and no rejected facts at all. This query is the
-- contract behind PRO-04's third criterion - composition reads facts through
-- it, so a corrected fact is the one used from the moment it is corrected.
SELECT f.id::text AS id, f.document_id::text AS document_id, f.kind,
       coalesce(f.corrected_value, f.value) AS value,
       f.span_start, f.span_end, f.status, f.extractor_version
FROM candidate.extracted_facts f
WHERE f.user_id = sqlc.arg(user_id)::uuid AND f.status <> 'rejected'
ORDER BY f.span_start, f.span_end, f.kind;

-- name: ListExamples :many
-- The owner's evidence bank, most recently changed first. Owner-scoped by
-- policy; the filter repeats it so the plan uses the index.
SELECT id::text AS id, title, coalesce(competency, '')::text AS competency,
       situation, task, action, result, created_at, updated_at
FROM candidate.evidence_examples
WHERE user_id = sqlc.arg(user_id)::uuid
ORDER BY updated_at DESC, id;

-- name: InsertExample :one
INSERT INTO candidate.evidence_examples
    (id, user_id, title, competency, situation, task, action, result)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(title)::text,
        NULLIF(sqlc.arg(competency)::text, ''), sqlc.arg(situation)::text,
        sqlc.arg(task)::text, sqlc.arg(action)::text, sqlc.arg(result)::text)
RETURNING id::text AS id, title, coalesce(competency, '')::text AS competency,
          situation, task, action, result, created_at, updated_at;

-- name: UpdateExample :many
-- Many rather than one, so "not yours" and "absent" are the same empty
-- answer rather than an error the caller has to tell apart.
UPDATE candidate.evidence_examples
SET title = sqlc.arg(title)::text, competency = NULLIF(sqlc.arg(competency)::text, ''),
    situation = sqlc.arg(situation)::text, task = sqlc.arg(task)::text,
    action = sqlc.arg(action)::text, result = sqlc.arg(result)::text,
    updated_at = now()
WHERE id = sqlc.arg(id)::uuid
RETURNING id::text AS id, title, coalesce(competency, '')::text AS competency,
          situation, task, action, result, created_at, updated_at;

-- name: DeleteExample :execrows
DELETE FROM candidate.evidence_examples WHERE id = sqlc.arg(id)::uuid;

-- name: InsertImprovementDecision :exec
INSERT INTO candidate.improvement_consents (id, user_id, session_id, decision, consent_version)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(session_id)::uuid,
        sqlc.arg(decision)::text, sqlc.arg(consent_version)::text);

-- name: ImprovementDecisions :many
-- Every decision the owner made, oldest first, for the store to fold into
-- each session's standing. Filtered to one session when one is named.
SELECT session_id::text AS session_id, decision, consent_version, recorded_at
FROM candidate.improvement_consents
WHERE user_id = sqlc.arg(user_id)::uuid
  AND (sqlc.narg(session_id)::uuid IS NULL OR session_id = sqlc.narg(session_id)::uuid)
ORDER BY recorded_at, id;

-- name: ListRecordingConsents :many
-- What each of the owner's practice sessions was consented to keep, newest
-- first, including sessions since erased.
SELECT session_id::text AS session_id, recording_preference, consent_version, given_at
FROM candidate.recording_consents
WHERE user_id = sqlc.arg(user_id)::uuid
ORDER BY given_at DESC, session_id;

-- name: InsertStudyDecision :exec
INSERT INTO candidate.engine_study_enrolments (id, user_id, decision, first_arm, reference, operator_id)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(decision)::text,
        sqlc.narg(first_arm)::text, sqlc.arg(reference)::text, sqlc.arg(operator_id)::uuid);

-- name: StudyDecisions :many
-- Every enrolment and withdrawal for the owner, oldest first, for the store
-- to fold into a standing.
SELECT decision, coalesce(first_arm, '')::text AS first_arm, reference,
       operator_id::text AS operator_id, recorded_at
FROM candidate.engine_study_enrolments
WHERE user_id = sqlc.arg(user_id)::uuid
ORDER BY recorded_at, id;

-- name: LockStudyParticipant :exec
-- Serialises arm assignment for one person, so two sessions starting at once
-- cannot both be counted as the same position in the alternation.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(user_id)::text, 21));

-- name: StudyArmOf :one
SELECT arm FROM candidate.engine_study_arms
WHERE user_id = sqlc.arg(user_id)::uuid AND session_id = sqlc.arg(session_id)::uuid;

-- name: CountStudyArms :one
SELECT count(*)::int AS assigned FROM candidate.engine_study_arms
WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: InsertStudyArm :exec
INSERT INTO candidate.engine_study_arms (session_id, user_id, arm)
VALUES (sqlc.arg(session_id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(arm)::text)
ON CONFLICT (session_id) DO NOTHING;
