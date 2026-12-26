-- +goose Up
ALTER TABLE sessions
    DROP CONSTRAINT sessions_method_check,
    ADD CONSTRAINT sessions_method_check CHECK (method IN ('', 'password', 'code', 'slack', 'passkey'));

CREATE TABLE passkeys (
    -- Passkeys are listed and removed by id. credential_id is what browsers know
    -- one by.
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id bytea NOT NULL UNIQUE,
    -- COSE format.
    public_key bytea NOT NULL,
    -- The make of what keeps it, or all zeros if it didn't say.
    aaguid uuid NOT NULL,
    -- How browsers can reach it, like internal, usb, or hybrid.
    transports text[] NOT NULL,
    -- Goes up with each use on security keys, so a copy can be noticed. Synced
    -- passkeys leave it at 0.
    sign_count bigint NOT NULL,
    -- It may be copied to other devices, which never changes, and whether it has
    -- been yet.
    backup_eligible boolean NOT NULL,
    backed_up boolean NOT NULL,
    user_agent text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX passkeys_user_id_idx ON passkeys (user_id);

-- What a browser was asked to sign. Each works once.
CREATE TABLE passkey_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Who is adding a passkey, or null for a sign-in.
    user_id uuid REFERENCES users (id) ON DELETE CASCADE,
    -- The WebAuthn library's SessionData.
    data jsonb NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE INDEX passkey_requests_user_id_idx ON passkey_requests (user_id);
CREATE INDEX passkey_requests_expires_at_idx ON passkey_requests (expires_at);

-- +goose Down
DROP TABLE passkey_requests;
DROP TABLE passkeys;
DELETE FROM sessions WHERE method = 'passkey';
ALTER TABLE sessions
    DROP CONSTRAINT sessions_method_check,
    ADD CONSTRAINT sessions_method_check CHECK (method IN ('', 'password', 'code', 'slack'));
