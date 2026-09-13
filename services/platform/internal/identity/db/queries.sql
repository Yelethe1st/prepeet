-- Identity's queries. sqlc generates the Go in this directory from this file;
-- ADR-0008 records why they moved here from hand-written pgx.
--
-- Nothing here is tenant scoped, because identity is not: a person is not owned
-- by a tenant. Membership carries the tenant and its policy. See ADR-0002.
--
-- Several statements below are deliberately reached only inside a transaction
-- that has already set the acting user, because row-level security, not a WHERE
-- clause, is what decides which rows they can see. The repository is where that
-- happens; sqlc's Queries takes the transaction and cannot set it itself.

-- name: FindCredentialsByEmail :one
-- The login read. Returns nothing for a suspended or deleted account, so those
-- fail exactly as a wrong password does rather than in a distinguishable way.
SELECT u.id::text AS user_id, c.password_hash
FROM identity.users u
JOIN identity.credentials c ON c.user_id = u.id
WHERE u.email = $1 AND u.status = 'active';

-- name: FindPasswordHashByUser :one
-- The stored hash for one account, by identifier rather than by address.
--
-- Reauthentication already knows whose session it is holding, so it must not
-- take an address: accepting one would let somebody prove a different person's
-- password and have the answer applied to their own session.
SELECT c.password_hash
FROM identity.credentials c
WHERE c.user_id = sqlc.arg(user_id)::uuid;

-- name: FindUserByID :one
-- The fields GET /me reports, and only those. A SELECT * here would put status
-- and version into a struct one refactor away from being serialised to a
-- browser, and a person's suspension status is not theirs to read from an
-- endpoint about themselves.
--
-- The names come back coalesced to '' so the generated field stays a string.
-- The absence is not lost by that: nothing anywhere writes a name of '' except
-- somebody deliberately clearing theirs, and "cleared" and "never given" mean
-- the same thing to every reader, which is to fall back to the address.
SELECT id::text AS id,
       coalesce(email::text, '')::text AS email,
       coalesce(first_name, '')::text AS first_name,
       coalesce(last_name, '')::text AS last_name,
       email_verified
FROM identity.users
WHERE id = $1 AND status <> 'deleted';

-- name: MembershipExists :one
-- The one membership check in the system. Everything downstream reads the
-- selection from the session rather than re-deriving it, so this is the only
-- place it can be got wrong. An invited membership counts: selecting the
-- workspace is how an invitation is accepted, and the activation below runs
-- in the same transaction. A revoked one never does.
SELECT EXISTS (
    SELECT 1 FROM tenancy.memberships
    WHERE user_id = $1 AND tenant_id = $2 AND status IN ('active', 'invited')
) AS permitted;

-- name: ActivateInvitedMembership :execrows
-- Selecting the workspace accepts the invitation. Runs under the tenant's
-- own scope, entered only after the membership check above passed.
UPDATE tenancy.memberships
SET status = 'active', version = version + 1, updated_at = now()
WHERE user_id = $1 AND tenant_id = $2 AND status = 'invited';

-- name: SetSessionActiveTenant :exec
-- An empty string clears the selection rather than failing, which is what
-- leaving a workspace means.
UPDATE identity.sessions SET active_tenant_id = nullif(sqlc.arg(tenant_id)::text, '')::uuid
WHERE id = sqlc.arg(session_id)::uuid;

-- name: InsertAuditEvent :exec
-- tenant_id is left NULL because tenant selection happens before a tenant is
-- chosen. The audit policy makes such a row writable and readable by its own
-- actor, which is the only meaningful scope it has.
INSERT INTO audit.events
    (id, tenant_id, actor_id, actor_type, action, subject_type, subject_id, outcome, request_id)
VALUES (sqlc.arg(id)::uuid, NULL, sqlc.arg(actor_id)::uuid, 'user', sqlc.arg(action)::text,
        nullif(sqlc.arg(subject_type)::text, ''), nullif(sqlc.arg(subject_id)::text, ''),
        sqlc.arg(outcome)::text, nullif(sqlc.arg(request_id)::text, ''));

-- name: FindRole :one
-- A revoked membership is not found, so revoking one takes effect on the next
-- request rather than whenever a session happens to end.
SELECT role FROM tenancy.memberships
WHERE user_id = $1 AND tenant_id = $2 AND status = 'active';

-- name: ListMembershipsByUser :many
-- The WHERE on user_id is not the security boundary. It is a filter for the
-- planner; the policy from migration 0007 would refuse the rows even if it were
-- removed, which is the property that makes forgetting it survivable.
SELECT m.tenant_id::text AS tenant_id, t.name AS tenant_name, m.status, m.role
FROM tenancy.memberships m
JOIN tenancy.tenants t ON t.id = m.tenant_id
WHERE m.user_id = $1 AND m.status <> 'revoked'
ORDER BY t.name;

-- name: InsertUser :exec
-- The four creation paths all arrive here, and two of them have no name to
-- give: a provider that returns no name claim, and invitation provisioning,
-- which creates a candidate before anybody has asked them anything. Those pass
-- empty strings, which are written as nulls rather than as a name that is the
-- empty string, so the column keeps meaning "nobody has said".
INSERT INTO identity.users (id, email, first_name, last_name)
VALUES (
    $1,
    $2,
    nullif(sqlc.arg(first_name)::text, ''),
    nullif(sqlc.arg(last_name)::text, '')
);

-- name: UpdateUserName :exec
-- Both names together, because they are one answer to one question and a
-- partial update would make "clear my surname" indistinguishable from "leave
-- it alone". An empty string clears, which a person is entitled to do.
UPDATE identity.users
SET first_name = nullif(sqlc.arg(first_name)::text, ''),
    last_name = nullif(sqlc.arg(last_name)::text, ''),
    updated_at = now()
WHERE id = sqlc.arg(user_id)::uuid AND status <> 'deleted';

-- name: InsertCredentials :exec
INSERT INTO identity.credentials (user_id, password_hash) VALUES ($1, $2);

-- name: InsertTenant :exec
-- Reachable only from a transaction already scoped to the identifier being
-- inserted: the policy on tenancy.tenants is written against the primary key,
-- since a tenants table carrying a tenant_id would be circular. Nothing can
-- create the first tenant from outside.
INSERT INTO tenancy.tenants (id, name, slug, region) VALUES ($1, $2, $3, $4);

-- name: InsertOwningMembership :exec
-- What makes a workspace administrable. A tenant without one is a row nobody
-- can reach, including support.
INSERT INTO tenancy.memberships (id, tenant_id, user_id, status, role)
VALUES ($1, $2, $3, 'active', 'owner');

-- name: UpdatePasswordHash :exec
-- Used when a successful login verified against outdated argon2 parameters.
UPDATE identity.credentials SET password_hash = $2, updated_at = now() WHERE user_id = $1;

-- name: InsertSession :exec
-- The active tenant is written here rather than only by SelectTenant, because
-- a rotation issues a row that must keep the workspace its predecessor was
-- acting under. Empty means no workspace, which is what a fresh sign-in has.
INSERT INTO identity.sessions
    (id, user_id, family_id, session_token_hash, refresh_token_hash,
     issued_at, expires_at, refresh_expires_at, authenticated_at, active_tenant_id)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(family_id)::uuid,
        sqlc.arg(session_token_hash)::text, sqlc.arg(refresh_token_hash)::text,
        sqlc.arg(issued_at)::timestamptz, sqlc.arg(expires_at)::timestamptz,
        sqlc.arg(refresh_expires_at)::timestamptz, sqlc.arg(authenticated_at)::timestamptz,
        nullif(sqlc.arg(active_tenant_id)::text, '')::uuid);

-- name: FindSessionByToken :one
-- The session, and whether the account behind it has confirmed its address.
--
-- Joined here rather than read separately because every authorization decision
-- needs both and this read already happens: a second query per decision is a
-- cost paid on every request to answer something the first one was one column
-- away from.
SELECT s.id::text AS id, s.user_id::text AS user_id, s.family_id::text AS family_id,
       s.session_token_hash, s.refresh_token_hash,
       s.issued_at, s.expires_at, s.refresh_expires_at, s.authenticated_at,
       s.retired_at, s.revoked_at,
       coalesce(s.active_tenant_id::text, '')::text AS active_tenant_id,
       u.email_verified
FROM identity.sessions s
JOIN identity.users u ON u.id = s.user_id
WHERE s.session_token_hash = $1;

-- name: FindSessionByRefresh :one
-- Finds retired rows too, deliberately. Finding one is exactly how token reuse
-- is detected, so excluding them would remove the signal.
SELECT s.id::text AS id, s.user_id::text AS user_id, s.family_id::text AS family_id,
       s.session_token_hash, s.refresh_token_hash,
       s.issued_at, s.expires_at, s.refresh_expires_at, s.authenticated_at,
       s.retired_at, s.revoked_at,
       coalesce(s.active_tenant_id::text, '')::text AS active_tenant_id,
       u.email_verified
FROM identity.sessions s
JOIN identity.users u ON u.id = s.user_id
WHERE s.refresh_token_hash = $1;

-- name: ClaimRefresh :one
-- Retire a live refresh token and answer the row, in one statement.
--
-- The guard is in the UPDATE rather than in a read before it, which is the
-- whole point: two refreshes arriving together both used to read the row as
-- live, both believe they had retired it, and both issue a descendant. A
-- family with two live branches cannot say which branch is the thief.
--
-- Zero rows means this token is not live: no such token, already rotated away,
-- revoked, or past its expiry. The caller reads the row separately to say
-- which, because only one of those is reuse.
-- The join is in a CTE because an UPDATE cannot join in its RETURNING clause.
-- It is here so this row is the same shape as the other two session reads: the
-- service converts the generated struct directly, which Go allows only while
-- they agree exactly, and that is what stops a column being silently dropped.
WITH claimed AS (
    UPDATE identity.sessions
    SET retired_at = sqlc.arg(retired_at)::timestamptz
    WHERE refresh_token_hash = sqlc.arg(refresh_token_hash)::text
      AND retired_at IS NULL
      AND revoked_at IS NULL
      AND refresh_expires_at > sqlc.arg(retired_at)::timestamptz
    RETURNING *
)
SELECT c.id::text AS id, c.user_id::text AS user_id, c.family_id::text AS family_id,
       c.session_token_hash, c.refresh_token_hash,
       c.issued_at, c.expires_at, c.refresh_expires_at, c.authenticated_at,
       c.retired_at, c.revoked_at,
       coalesce(c.active_tenant_id::text, '')::text AS active_tenant_id,
       u.email_verified
FROM claimed c
JOIN identity.users u ON u.id = c.user_id;

-- name: RetireSession :exec
-- Retired is not revoked. A retired row stays valid to look up precisely so
-- that presenting its refresh token can be recognised as reuse.
UPDATE identity.sessions SET retired_at = $2 WHERE id = $1 AND retired_at IS NULL;

-- name: RevokeSession :exec
-- One row, for the one case where the rest of the family must survive it.
--
-- Stepping up issues a successor inside the same family and then ends its
-- predecessor. Retiring is not enough: a retired row still resolves, which is
-- deliberate so that presenting its refresh token reads as reuse, and it would
-- leave two live sessions from one act. Revoking the family instead would take
-- the successor with it.
UPDATE identity.sessions
SET revoked_at = sqlc.arg(revoked_at)::timestamptz,
    revoked_reason = sqlc.arg(reason)::text
WHERE id = sqlc.arg(id)::uuid AND revoked_at IS NULL;

-- name: RevokeFamily :exec
-- Whole family rather than one row, because a reused refresh token means the
-- legitimate client cannot be told from the attacker, and revoking only the row
-- that was reused would leave whichever of them holds the current pair.
UPDATE identity.sessions
SET revoked_at = sqlc.arg(revoked_at)::timestamptz,
    revoked_reason = sqlc.arg(reason)::text
WHERE family_id = sqlc.arg(family_id)::uuid AND revoked_at IS NULL;

-- name: SupersedeActionTokens :exec
-- Requesting a new token invalidates every live one of the same purpose, so
-- only the newest email works. Run in the same transaction as the insert that
-- replaces them: a supersede that commits without its successor would leave
-- the person with no working token at all.
UPDATE identity.action_tokens
SET superseded_at = now()
WHERE user_id = sqlc.arg(user_id)::uuid
  AND purpose = sqlc.arg(purpose)::text
  AND used_at IS NULL
  AND superseded_at IS NULL;

-- name: InsertActionToken :exec
INSERT INTO identity.action_tokens (id, user_id, purpose, token_hash, expires_at)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(purpose)::text,
        sqlc.arg(token_hash)::text, sqlc.arg(expires_at)::timestamptz);

-- name: FindActionTokenByHash :one
-- Reads the token whatever its state, because the states are the outcomes:
-- expired, used and superseded each earn their own explanation, and a query
-- that filtered them out would collapse all three into "invalid".
SELECT id::text AS id, user_id::text AS user_id, purpose,
       expires_at, used_at, superseded_at, attempts
FROM identity.action_tokens
WHERE token_hash = sqlc.arg(token_hash)::text;

-- name: FindLiveOTP :one
-- A code is looked up by who it was issued to rather than by hash, because
-- six digits are not unique enough to be an address. Newest first: after a
-- resend the person may still have both emails open.
SELECT id::text AS id, token_hash, expires_at, attempts
FROM identity.action_tokens
WHERE user_id = sqlc.arg(user_id)::uuid
  AND purpose = 'otp'
  AND used_at IS NULL
  AND superseded_at IS NULL
ORDER BY created_at DESC
LIMIT 1;

-- name: MarkActionTokenUsed :execrows
-- The guard columns repeat the liveness check so that two concurrent
-- presentations of one token race on the row update rather than both
-- succeeding: the loser sees zero rows and reports the token used.
UPDATE identity.action_tokens
SET used_at = now()
WHERE id = sqlc.arg(id)::uuid
  AND used_at IS NULL
  AND superseded_at IS NULL;

-- name: RecordTokenAttempt :one
-- Counts a wrong guess and reports the total, so the caller can kill the
-- token at the cap. Only the OTP path calls this: a 32-byte token is not
-- guessable, a six-digit code is.
UPDATE identity.action_tokens
SET attempts = attempts + 1
WHERE id = sqlc.arg(id)::uuid
RETURNING attempts;

-- name: MarkEmailVerified :exec
UPDATE identity.users SET email_verified = true, updated_at = now()
WHERE id = sqlc.arg(user_id)::uuid;

-- name: RevokeAllSessions :exec
-- Every family, not one: after a password reset the old sessions may be the
-- attacker's, and after a recovery the person expects to be the only one
-- signed in.
UPDATE identity.sessions
SET revoked_at = sqlc.arg(revoked_at)::timestamptz,
    revoked_reason = sqlc.arg(reason)::text
WHERE user_id = sqlc.arg(user_id)::uuid AND revoked_at IS NULL;

-- name: InsertElevation :exec
INSERT INTO identity.elevations (id, user_id, reason, ticket, expires_at)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(reason)::text,
        sqlc.arg(ticket)::text, sqlc.arg(expires_at)::timestamptz);

-- name: ActiveElevationByUser :one
-- The newest grant still alive. Expiry is compared here, at read time, so an
-- elevation dies at its timestamp whether or not anything else runs.
SELECT id::text AS id, reason, ticket, granted_at, expires_at
FROM identity.elevations
WHERE user_id = sqlc.arg(user_id)::uuid
  AND revoked_at IS NULL
  AND expires_at > now()
ORDER BY expires_at DESC
LIMIT 1;

-- name: RevokeElevation :execrows
-- Guarded on liveness: revoking an already-dead grant reports zero rows and
-- the caller says so, rather than stamping a second ending on it.
UPDATE identity.elevations
SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)::uuid
WHERE id = sqlc.arg(id)::uuid AND revoked_at IS NULL AND expires_at > now();

-- name: ListActiveElevations :many
-- The visibility criterion: who is elevated right now, for the operator and
-- their team. Joined to users so the list names people, not identifiers.
SELECT e.id::text AS id, e.user_id::text AS user_id,
       coalesce(u.email::text, '')::text AS email,
       e.reason, e.ticket, e.granted_at, e.expires_at
FROM identity.elevations e
JOIN identity.users u ON u.id = e.user_id
WHERE e.revoked_at IS NULL AND e.expires_at > now()
ORDER BY e.expires_at;

-- name: InsertElevatedRequestAudit :exec
-- One row per authenticated request made under an active grant: the record
-- that access happened, whether or not anything was read, which is the
-- ticket's own wording. Written from session lookup, the choke point every
-- request passes exactly once.
INSERT INTO audit.events
    (id, tenant_id, actor_id, actor_type, action, subject_type, subject_id, outcome, detail, request_id)
VALUES (sqlc.arg(id)::uuid, NULL, sqlc.arg(actor_id)::uuid, 'user',
        'identity.elevated_request', 'elevation', sqlc.arg(grant_id)::text, 'allowed',
        sqlc.arg(detail)::jsonb, nullif(sqlc.arg(request_id)::text, ''));

-- name: InsertElevationAudit :exec
-- Grants and revocations, with reason and ticket in the detail so the trail
-- answers "why" without a join.
INSERT INTO audit.events
    (id, tenant_id, actor_id, actor_type, action, subject_type, subject_id, outcome, detail)
VALUES (sqlc.arg(id)::uuid, NULL, sqlc.arg(actor_id)::uuid, 'user',
        sqlc.arg(action)::text, 'elevation', sqlc.arg(grant_id)::text,
        sqlc.arg(outcome)::text, sqlc.arg(detail)::jsonb);

-- ── TEN-02: member administration. Every statement here runs in a
-- transaction scoped to the administrator's active tenant, so the policy
-- from 0001 confines each to one workspace.

-- name: ListMembers :many
SELECT m.id::text AS membership_id, m.user_id::text AS user_id,
       coalesce(u.email::text, '')::text AS email,
       m.role, m.status, m.version, m.created_at
FROM tenancy.memberships m
JOIN identity.users u ON u.id = m.user_id
WHERE m.tenant_id = sqlc.arg(tenant_id)::uuid
ORDER BY m.created_at, m.id;

-- name: FindActiveUserByEmail :one
SELECT id::text AS id FROM identity.users
WHERE email = sqlc.arg(email) AND status = 'active';

-- name: FindMembershipInTenant :one
SELECT id::text AS id, user_id::text AS user_id, role, status, version
FROM tenancy.memberships
WHERE id = sqlc.arg(id)::uuid AND tenant_id = sqlc.arg(tenant_id)::uuid;

-- name: FindMembershipByUser :one
SELECT id::text AS id, role, status, version
FROM tenancy.memberships
WHERE user_id = sqlc.arg(user_id)::uuid AND tenant_id = sqlc.arg(tenant_id)::uuid;

-- name: InsertInvitedMembership :exec
INSERT INTO tenancy.memberships (id, tenant_id, user_id, status, role)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(tenant_id)::uuid, sqlc.arg(user_id)::uuid,
        'invited', sqlc.arg(role)::text);

-- name: ReinviteMembership :execrows
-- A revoked person invited again gets their old row back as a fresh
-- invitation, because the row's history - decisions they recorded - is why
-- it was never deleted.
UPDATE tenancy.memberships
SET status = 'invited', role = sqlc.arg(role)::text,
    version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id)::uuid AND status = 'revoked';

-- name: ChangeMembershipRole :execrows
-- Version-guarded, and never touching an owner: the anchor role is not this
-- surface's to assign or remove.
UPDATE tenancy.memberships
SET role = sqlc.arg(role)::text, version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id)::uuid
  AND version = sqlc.arg(expected_version)::integer
  AND role <> 'owner';

-- name: RevokeMembership :execrows
UPDATE tenancy.memberships
SET status = 'revoked', version = version + 1, updated_at = now()
WHERE id = sqlc.arg(id)::uuid
  AND version = sqlc.arg(expected_version)::integer
  AND role <> 'owner' AND status <> 'revoked';

-- name: InsertTenantAuditEvent :exec
-- The member-administration audit row: tenant-scoped, with the detail the
-- box demands - a role change carries the previous value.
INSERT INTO audit.events
    (id, tenant_id, actor_id, actor_type, action, subject_type, subject_id, outcome, detail)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(tenant_id)::uuid, sqlc.arg(actor_id)::uuid, 'user',
        sqlc.arg(action)::text, nullif(sqlc.arg(subject_type)::text, ''),
        nullif(sqlc.arg(subject_id)::text, ''), sqlc.arg(outcome)::text,
        sqlc.arg(detail)::jsonb);

-- name: InsertOAuthState :exec
-- Mint one in-flight authorisation. The state is stored hashed; the verifier
-- must be plaintext because the provider's token endpoint has to receive it.
INSERT INTO identity.oauth_states
    (id, provider, state_hash, transaction_hash, code_verifier, redirect_to, expires_at)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(provider)::text, sqlc.arg(state_hash)::text,
        sqlc.arg(transaction_hash)::text,
        sqlc.arg(code_verifier)::text, sqlc.arg(redirect_to)::text, sqlc.arg(expires_at)::timestamptz);

-- name: ConsumeOAuthState :one
-- Take the state exactly once.
--
-- The condition is the guarantee: used_at IS NULL is checked in the UPDATE
-- rather than read first and written after, so two callbacks arriving together
-- cannot both find it unused. The loser updates no row and is told the state
-- is spent, which is what a replay is.
UPDATE identity.oauth_states
SET used_at = now()
WHERE state_hash = sqlc.arg(state_hash)::text
  AND used_at IS NULL
RETURNING id::text AS id, provider, transaction_hash, code_verifier, redirect_to, expires_at;

-- name: FindOAuthIdentity :one
-- Which person this provider account signs in as, by the provider's own
-- subject and never by email.
SELECT id::text AS id, user_id::text AS user_id, provider, subject, email
FROM identity.oauth_identities
WHERE provider = sqlc.arg(provider)::text AND subject = sqlc.arg(subject)::text;

-- name: LinkOAuthIdentity :exec
-- Link a provider account to a person, or refresh what we know about a link
-- that already exists.
INSERT INTO identity.oauth_identities (id, user_id, provider, subject, email)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(user_id)::uuid, sqlc.arg(provider)::text,
        sqlc.arg(subject)::text, sqlc.arg(email)::text)
ON CONFLICT (provider, subject)
DO UPDATE SET email = excluded.email, last_seen = now();

-- name: DeleteExpiredOAuthStates :exec
-- Sweep the abandoned ones. People start a sign-in and wander off.
DELETE FROM identity.oauth_states
WHERE expires_at < sqlc.arg(before)::timestamptz;

-- name: InsertSensitiveReadEvent :exec
-- One row per access to restricted content, written before the content is
-- served.
--
-- Separate from InsertAuditEvent because that one hardcodes a NULL tenant for
-- the sign-in path, and a sensitive read may happen inside a workspace. The
-- actor is nullable here for the case that one is: a request with no usable
-- session still made an attempt, and an attempt nobody can attribute is more
-- worth recording than less.
INSERT INTO audit.events
    (id, tenant_id, actor_id, actor_type, action, subject_type, subject_id, outcome, request_id)
VALUES (sqlc.arg(id)::uuid,
        nullif(sqlc.arg(tenant_id)::text, '')::uuid,
        nullif(sqlc.arg(actor_id)::text, '')::uuid,
        'user',
        sqlc.arg(action)::text,
        nullif(sqlc.arg(subject_type)::text, ''),
        nullif(sqlc.arg(subject_id)::text, ''),
        sqlc.arg(outcome)::text,
        nullif(sqlc.arg(request_id)::text, ''));
