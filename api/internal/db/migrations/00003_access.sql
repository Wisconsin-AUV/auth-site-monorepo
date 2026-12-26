-- +goose Up
ALTER TABLE apps
    -- A small image as a data: URL, so showing it asks no other server.
    ADD COLUMN icon text NOT NULL DEFAULT '',
    ADD COLUMN url text NOT NULL DEFAULT '',
    -- Anyone with an account can use it, unless their own setting or groups say
    -- otherwise.
    ADD COLUMN open boolean NOT NULL DEFAULT false,
    ADD COLUMN default_role text,
    ADD COLUMN roles_sent_at timestamptz,
    -- This site's own app, for the account pages and the admin panel.
    ADD COLUMN internal boolean NOT NULL DEFAULT false;

-- Leaves the apps people already use working.
UPDATE apps SET open = true;

CREATE UNIQUE INDEX apps_one_internal_idx ON apps (internal) WHERE internal;

CREATE TABLE app_roles (
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    -- What the app receives.
    key text NOT NULL,
    label text NOT NULL,
    -- For people to read. The app decides what a role can do.
    permissions text[] NOT NULL DEFAULT '{}',
    -- Lowest role first.
    position int NOT NULL,
    -- Set while the app's list leaves it out. People who have it keep it.
    removed_at timestamptz,
    PRIMARY KEY (app_id, key)
);

ALTER TABLE apps ADD FOREIGN KEY (id, default_role) REFERENCES app_roles (app_id, key);

CREATE TABLE groups (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX groups_name_key ON groups (lower(name));

CREATE TABLE group_members (
    group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);

CREATE INDEX group_members_user_id_idx ON group_members (user_id);

CREATE TABLE app_group_access (
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    -- Null gives access without a role.
    role text,
    PRIMARY KEY (app_id, group_id),
    FOREIGN KEY (app_id, role) REFERENCES app_roles (app_id, key)
);

CREATE INDEX app_group_access_group_id_idx ON app_group_access (group_id);

-- One person's own setting for an app, which overrides their groups.
CREATE TABLE app_user_access (
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    allowed boolean NOT NULL,
    PRIMARY KEY (app_id, user_id)
);

CREATE INDEX app_user_access_user_id_idx ON app_user_access (user_id);

CREATE TABLE app_user_roles (
    app_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role text NOT NULL,
    PRIMARY KEY (app_id, user_id, role),
    FOREIGN KEY (app_id, user_id) REFERENCES app_user_access (app_id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (app_id, role) REFERENCES app_roles (app_id, key)
);

-- Who can use what. Every check goes through this view, so the pages that
-- explain someone's access can't disagree with what an app is told.
CREATE VIEW app_access AS
SELECT
    a.id AS app_id,
    u.id AS user_id,
    s.source,
    (s.source = 'groups' OR s.source = 'everyone' OR (s.source = 'own' AND own.allowed))::boolean AS allowed,
    ARRAY(
        SELECT r.key FROM app_roles r
        WHERE r.app_id = a.id AND CASE s.source
            WHEN 'own' THEN own.allowed AND EXISTS (
                SELECT 1 FROM app_user_roles ur
                WHERE ur.app_id = a.id AND ur.user_id = u.id AND ur.role = r.key
            )
            WHEN 'groups' THEN EXISTS (
                SELECT 1 FROM app_group_access ga
                JOIN group_members m ON m.group_id = ga.group_id
                WHERE ga.app_id = a.id AND m.user_id = u.id AND ga.role = r.key
            )
            WHEN 'everyone' THEN r.key = a.default_role
            ELSE false
        END
        ORDER BY r.position, r.key
    )::text[] AS roles
FROM apps a
CROSS JOIN users u
LEFT JOIN app_user_access own ON own.app_id = a.id AND own.user_id = u.id
CROSS JOIN LATERAL (
    -- The first of these that applies wins.
    SELECT CASE
        WHEN u.disabled THEN 'deactivated'
        WHEN own.user_id IS NOT NULL THEN 'own'
        WHEN EXISTS (
            SELECT 1 FROM app_group_access ga
            JOIN group_members m ON m.group_id = ga.group_id
            WHERE ga.app_id = a.id AND m.user_id = u.id
        ) THEN 'groups'
        WHEN a.open THEN 'everyone'
        ELSE 'none'
    END::text AS source
) s;

-- +goose StatementBegin
CREATE FUNCTION is_admin(id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM app_access x JOIN apps a ON a.id = x.app_id
        WHERE a.internal AND x.user_id = $1 AND 'admin' = ANY (x.roles)
    )
$$;
-- +goose StatementEnd

WITH site AS (
    INSERT INTO apps (name, open, internal) VALUES ('Wisconsin AUV Auth', true, true) RETURNING id
)
INSERT INTO app_roles (app_id, key, label, permissions, position)
SELECT site.id, r.key, r.label, r.permissions, r.position
FROM site, (VALUES
    ('user', 'User', ARRAY['Manage their own account and open their apps'], 0),
    ('admin', 'Admin', ARRAY['Manage people, apps, groups, and settings'], 1)
) AS r (key, label, permissions, position);

UPDATE apps SET default_role = 'user' WHERE internal;

INSERT INTO app_user_access (app_id, user_id, allowed)
SELECT a.id, u.id, true FROM apps a, users u WHERE a.internal AND u.admin;
INSERT INTO app_user_roles (app_id, user_id, role)
SELECT a.id, u.id, 'admin' FROM apps a, users u WHERE a.internal AND u.admin;

ALTER TABLE users DROP COLUMN admin;

CREATE TABLE invite_groups (
    invite_id bigint NOT NULL REFERENCES invites (id) ON DELETE CASCADE,
    group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    PRIMARY KEY (invite_id, group_id)
);

-- These promised to make someone an admin, which only a group can do. Better to
-- stop working than to do less.
UPDATE invites SET revoked_at = now() WHERE admin AND revoked_at IS NULL;
ALTER TABLE invites DROP COLUMN admin;

-- Browsers signed in to the account pages. They belong to a session on the
-- sign-in site, so ending that one signs them out here too.
CREATE TABLE id_sessions (
    -- SHA-256 of the cookie token, like sessions.
    token_hash bytea PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX id_sessions_session_id_idx ON id_sessions (session_id);

-- +goose Down
DROP TABLE id_sessions;
ALTER TABLE invites ADD COLUMN admin boolean NOT NULL DEFAULT false;
DROP TABLE invite_groups;
ALTER TABLE users ADD COLUMN admin boolean NOT NULL DEFAULT false;
UPDATE users SET admin = is_admin(id);
DROP FUNCTION is_admin;
DROP VIEW app_access;
DROP TABLE app_user_roles;
DROP TABLE app_user_access;
DROP TABLE app_group_access;
DROP TABLE group_members;
DROP TABLE groups;
DELETE FROM apps WHERE internal;
ALTER TABLE apps DROP COLUMN default_role;
DROP TABLE app_roles;
ALTER TABLE apps
    DROP COLUMN internal,
    DROP COLUMN roles_sent_at,
    DROP COLUMN open,
    DROP COLUMN url,
    DROP COLUMN icon;
