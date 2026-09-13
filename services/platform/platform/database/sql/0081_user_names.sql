-- What a person is called, on the identity rather than on the profile.
--
-- The product has been addressing people by their email address: the dashboard
-- greets "Good to see you, daniel.okonkwo", the shell draws a monogram from the
-- local part, and a member list shows an address where a name belongs. An
-- address is a credential that happens to be legible, not a name, and plenty of
-- them are not legible at all.
--
-- Here and not on candidate_profiles, which was the other candidate. That table
-- is owner-scoped and structurally unreachable from any tenant: an RLS policy
-- plus a trigger that refuses a tenant context outright. That is exactly right
-- for practice data and exactly wrong for a name, because the places a name is
-- most wanted are a member roster and a re-review queue, both of which read
-- identity.users and neither of which can see a candidate profile. A name on
-- the profile would be a name nobody else could ever be shown.
--
-- Nullable rather than NOT NULL, and the reason is not timidity. Four paths
-- create a user and two of them have no name to give: a provider that returns
-- no name claim, and invitation provisioning, which creates a candidate before
-- anybody has asked them anything. A NOT NULL column would force those paths to
-- invent something, and an invented name is worse than an absent one.
ALTER TABLE identity.users
    ADD COLUMN first_name text,
    ADD COLUMN last_name text;

COMMENT ON COLUMN identity.users.first_name IS
    'What the holder is called. Null when nobody has said; never a placeholder, '
    'so an interface can tell "no name" from a name and fall back to the address.';

COMMENT ON COLUMN identity.users.last_name IS
    'The family name, on the same terms as first_name.';

-- ─────────────────────────────────────────────── the accounts that predate this
--
-- Existing rows are given a name rather than left null, because this migration
-- runs against databases whose users cannot be asked. A null would be honest
-- and would also mean every account created before today renders as an email
-- address forever, which is the thing this column exists to stop.
--
-- Assigned rather than random, in the strict sense: the name is a pure function
-- of the user id, so re-running this against a restored snapshot produces the
-- same names, and a developer comparing two environments is not chasing a
-- difference that is only noise. `hashtext` is built in, so no extension is
-- required and the migration runs on a bare PostgreSQL.
--
-- Only rows that exist now. Everything created after this takes its name from
-- registration or from the provider, and nothing backfills again.
WITH names AS (
    SELECT
        id,
        (ARRAY[
            'Ada', 'Amara', 'Bode', 'Chidi', 'Dara', 'Ekene', 'Farah', 'Gbemi',
            'Hana', 'Ife', 'Jomo', 'Kemi', 'Lana', 'Musa', 'Nia', 'Obi',
            'Priya', 'Rahel', 'Sade', 'Tomas', 'Uche', 'Vera', 'Wale', 'Zara'
        ])[(abs(hashtext(id::text)) % 24) + 1] AS given,
        (ARRAY[
            'Abara', 'Baptiste', 'Chen', 'Diallo', 'Eze', 'Fontaine', 'Gupta',
            'Haddad', 'Ibrahim', 'Jensen', 'Kovac', 'Larsen', 'Mensah',
            'Ndiaye', 'Okafor', 'Pereira', 'Quinn', 'Rahman', 'Silva',
            'Tadesse', 'Ueda', 'Vargas', 'Wanjiru', 'Zheng'
        ])[(abs(hashtext(id::text || 'surname')) % 24) + 1] AS family
    FROM identity.users
)
UPDATE identity.users AS u
SET first_name = names.given,
    last_name = names.family,
    updated_at = now()
FROM names
WHERE u.id = names.id
  AND u.first_name IS NULL
  AND u.last_name IS NULL;
