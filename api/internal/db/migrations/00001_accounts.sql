-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    -- Username and email are stored lowercase so the unique constraints are
    -- case-insensitive.
    username text NOT NULL UNIQUE,
    email text NOT NULL UNIQUE,
    email_verified_at timestamptz,
    -- A changed email waits here until it is verified, so the old one keeps
    -- working in the meantime.
    pending_email text,
    -- Stands in for a role on this site until apps have roles of their own.
    admin boolean NOT NULL DEFAULT false,
    disabled boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz
);

-- Accounts that only sign in another way have no row.
CREATE TABLE passwords (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    -- argon2id in PHC format.
    hash text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Accounts on other services that can sign in as a user.
CREATE TABLE identities (
    provider text NOT NULL CHECK (provider IN ('slack')),
    -- The provider's own ID for the person.
    subject text NOT NULL,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject),
    UNIQUE (user_id, provider)
);

CREATE TABLE sessions (
    -- Sessions are listed and revoked by id, so the token hash never leaves
    -- the server.
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- SHA-256 of the cookie token, so reading the table does not leak sessions.
    token_hash bytea NOT NULL UNIQUE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_agent text NOT NULL DEFAULT '',
    -- ip and last_seen_at are refreshed at most every few minutes.
    ip text NOT NULL DEFAULT '',
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);

CREATE TABLE email_codes (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose text NOT NULL CHECK (purpose IN ('verify_email', 'reset_password', 'sign_in')),
    -- The address the code was sent to. Verifying moves the account to it.
    email text NOT NULL,
    -- Hashed with a key that isn't in the database. The code is too short for a
    -- plain hash to hide it.
    code_hash bytea NOT NULL,
    attempts int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, purpose)
);

-- Invite links let people sign up while sign-up is closed or outside the
-- sign-up domain. Only a hash of the token is kept.
CREATE TABLE invites (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_hash bytea NOT NULL UNIQUE,
    admin boolean NOT NULL DEFAULT false,
    max_uses int NOT NULL CHECK (max_uses > 0),
    uses int NOT NULL DEFAULT 0 CHECK (uses <= max_uses),
    note text NOT NULL DEFAULT '',
    -- Where the link was emailed, if it was.
    email text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE invite_uses (
    invite_id bigint NOT NULL REFERENCES invites (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    used_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (invite_id, user_id)
);

CREATE INDEX invite_uses_user_id_idx ON invite_uses (user_id);

-- Emails that may sign up once, whatever the sign-up settings.
CREATE TABLE approved_emails (
    -- Lowercase, like users.email.
    email text PRIMARY KEY,
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Set once the email signs up. It stays used if that account is deleted.
    used_by uuid REFERENCES users (id) ON DELETE SET NULL,
    used_at timestamptz
);

-- Settings changed in the admin panel. The environment still wins, so a row
-- only applies while its variable is unset.
CREATE TABLE settings (
    key text PRIMARY KEY,
    value text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid REFERENCES users (id) ON DELETE SET NULL
);

-- Who changed users, access, and settings. Names are copied in so an entry
-- still reads right after the actor or target is renamed or deleted.
CREATE TABLE audit_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    actor uuid REFERENCES users (id) ON DELETE SET NULL,
    actor_name text NOT NULL DEFAULT '',
    -- Dotted verb, like user.disable or invite.create.
    action text NOT NULL,
    target_type text NOT NULL DEFAULT '',
    target_id text NOT NULL DEFAULT '',
    target_name text NOT NULL DEFAULT '',
    details jsonb NOT NULL DEFAULT '{}',
    ip text NOT NULL DEFAULT ''
);

-- Entries are listed newest first by id, which the primary key covers.
CREATE INDEX audit_log_actor_idx ON audit_log (actor, id DESC);
-- text_pattern_ops lets the action prefix filter use the index.
CREATE INDEX audit_log_action_idx ON audit_log (action text_pattern_ops, id DESC);
CREATE INDEX audit_log_target_idx ON audit_log (target_type, target_id, id DESC);

CREATE TABLE backups (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    -- Made by the schedule, which deletes its own beyond AUTH_BACKUP_KEEP.
    scheduled boolean NOT NULL DEFAULT false,
    object_key text NOT NULL UNIQUE,
    size_bytes bigint NOT NULL DEFAULT 0,
    error text NOT NULL DEFAULT '',
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

CREATE UNIQUE INDEX backups_one_active_idx ON backups ((true)) WHERE status IN ('queued', 'running');
CREATE INDEX backups_created_at_idx ON backups (created_at DESC);

-- +goose Down
DROP TABLE backups;
DROP TABLE audit_log;
DROP TABLE settings;
DROP TABLE approved_emails;
DROP TABLE invite_uses;
DROP TABLE invites;
DROP TABLE email_codes;
DROP TABLE sessions;
DROP TABLE identities;
DROP TABLE passwords;
DROP TABLE users;
