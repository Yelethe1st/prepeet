-- The OAuth callback, bound to the browser that began it.
--
-- The flow already held a state and a PKCE verifier, and neither answers the
-- question this column does. State proves the callback belongs to an
-- authorisation this server started. PKCE proves the code is being exchanged by
-- the client that requested it, which is this server either way. Neither proves
-- the browser completing the round trip is the browser that started it.
--
-- Without that, an attacker begins authorisation for their own provider
-- account, holds the valid state and code, and induces a victim's browser to
-- submit the callback. Every existing check passes and the victim is signed
-- into the attacker's account, where whatever they do next belongs to somebody
-- else.
--
-- The hash of a secret that goes to the browser as a short-lived cookie and
-- comes back only from that browser. Hashed for the same reason state_hash is:
-- this table leaking must not let anybody complete somebody else's sign-in.
ALTER TABLE identity.oauth_states
    ADD COLUMN transaction_hash text NOT NULL DEFAULT '';

COMMENT ON COLUMN identity.oauth_states.transaction_hash IS
    'Hash of the cookie the initiating browser holds. A callback that cannot '
    'present it is refused however valid its state and code.';

-- The default exists only so the column can be added to a table that may hold
-- in-flight sign-ins, which are worth at most ten minutes. It is dropped
-- immediately, so nothing written after this migration can omit it.
ALTER TABLE identity.oauth_states
    ALTER COLUMN transaction_hash DROP DEFAULT;
