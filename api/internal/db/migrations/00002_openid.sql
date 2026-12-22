-- +goose Up
ALTER TABLE sessions
    -- When and how the person last proved who they are. Signing in again on the
    -- same browser updates these and keeps the session, so the apps it reached
    -- stay signed in.
    ADD COLUMN signed_in_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN method text NOT NULL DEFAULT '' CHECK (method IN ('', 'password', 'code', 'slack'));

UPDATE sessions SET signed_in_at = created_at;

CREATE TABLE apps (
    -- Also the OpenID client ID.
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    -- Off only for an app that has a secret and can't do PKCE.
    require_pkce boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- An app can have two secrets at once, so one can be replaced with no downtime.
CREATE TABLE app_secrets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    -- SHA-256. Secrets are random, so they don't need a slow hash.
    secret_hash bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX app_secrets_app_id_idx ON app_secrets (app_id);

-- Where an app may have people sent back to. Compared exactly.
CREATE TABLE app_redirect_uris (
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('sign_in', 'sign_out')),
    uri text NOT NULL,
    PRIMARY KEY (app_id, kind, uri)
);

-- One sign-in to an app. Every token from it hangs off this row, so deleting
-- it, or the session it belongs to, cancels them all.
CREATE TABLE app_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    scopes text[] NOT NULL,
    -- Copied from the session, which changes if the person signs in again.
    signed_in_at timestamptz NOT NULL,
    method text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX app_sessions_session_id_idx ON app_sessions (session_id);
CREATE INDEX app_sessions_app_id_idx ON app_sessions (app_id);

-- A sign-in an app asked for. It stays for a while after its code is used, so
-- using the code again can be noticed.
CREATE TABLE auth_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    redirect_uri text NOT NULL,
    response_mode text NOT NULL,
    scopes text[] NOT NULL,
    state text NOT NULL,
    nonce text NOT NULL,
    -- S256, or empty for an app that doesn't need PKCE.
    code_challenge text NOT NULL,
    login_hint text NOT NULL,
    -- The app wants an error instead of a sign-in page.
    silent boolean NOT NULL,
    -- The app wants a sign-in at least this recent.
    signed_in_after timestamptz,
    -- The app wants this person, from an ID token it sent. Not a foreign key,
    -- since the token can outlive the account.
    user_hint uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    -- Set when the person has signed in, just before the code is made.
    app_session_id uuid REFERENCES app_sessions (id) ON DELETE CASCADE,
    code_hash bytea UNIQUE,
    code_expires_at timestamptz,
    code_used_at timestamptz
);

CREATE INDEX auth_requests_expires_at_idx ON auth_requests (expires_at);
CREATE INDEX auth_requests_app_session_id_idx ON auth_requests (app_session_id);

CREATE TABLE access_tokens (
    -- The token an app holds is this ID, encrypted.
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    app_session_id uuid NOT NULL REFERENCES app_sessions (id) ON DELETE CASCADE,
    scopes text[] NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE INDEX access_tokens_app_session_id_idx ON access_tokens (app_session_id);
CREATE INDEX access_tokens_expires_at_idx ON access_tokens (expires_at);

-- Replaced tokens stay until the sign-in ends, so a copied one can be noticed
-- whenever it turns up.
CREATE TABLE refresh_tokens (
    token_hash bytea PRIMARY KEY,
    app_session_id uuid NOT NULL REFERENCES app_sessions (id) ON DELETE CASCADE,
    -- The token this one replaced.
    parent_hash bytea REFERENCES refresh_tokens (token_hash) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- -infinity for a token whose app asked again before ever using it.
    replaced_at timestamptz
);

CREATE INDEX refresh_tokens_app_session_id_idx ON refresh_tokens (app_session_id);
CREATE INDEX refresh_tokens_parent_hash_idx ON refresh_tokens (parent_hash);

CREATE TABLE signing_keys (
    id uuid PRIMARY KEY,
    -- PKCS #8, encrypted with a key derived from AUTH_ENCRYPTION_KEY.
    private_key bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE signing_keys;
DROP TABLE refresh_tokens;
DROP TABLE access_tokens;
DROP TABLE auth_requests;
DROP TABLE app_sessions;
DROP TABLE app_redirect_uris;
DROP TABLE app_secrets;
DROP TABLE apps;
ALTER TABLE sessions DROP COLUMN method, DROP COLUMN signed_in_at;
