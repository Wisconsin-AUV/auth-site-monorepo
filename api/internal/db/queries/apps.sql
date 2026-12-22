-- name: CreateApp :one
INSERT INTO apps (name, url, icon, require_pkce, backchannel_logout_uri, open)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: UpdateApp :one
UPDATE apps SET name = $2, url = $3, icon = $4, require_pkce = $5, backchannel_logout_uri = $6
WHERE id = $1 RETURNING *;

-- name: DeleteApp :exec
DELETE FROM apps WHERE id = $1;

-- name: GetApp :one
SELECT sqlc.embed(a),
    ARRAY(SELECT uri FROM app_redirect_uris WHERE app_id = a.id AND kind = 'sign_in' ORDER BY uri)::text[] AS sign_in_uris,
    ARRAY(SELECT uri FROM app_redirect_uris WHERE app_id = a.id AND kind = 'sign_out' ORDER BY uri)::text[] AS sign_out_uris
FROM apps a
WHERE a.id = $1;

-- name: LockInternalApp :one
SELECT * FROM apps WHERE internal FOR NO KEY UPDATE;

-- name: LockApp :one
-- Changes to an app's roles and to who has them take this first, so a role
-- can't be removed while it is being given.
SELECT * FROM apps WHERE id = $1 FOR NO KEY UPDATE;

-- name: ListApps :many
SELECT sqlc.embed(a),
    (SELECT count(*) FROM app_access x WHERE x.app_id = a.id AND x.allowed)::int AS user_count,
    (SELECT count(*) FROM app_roles r WHERE r.app_id = a.id AND r.removed_at IS NULL)::int AS role_count
FROM apps a
ORDER BY a.internal, lower(a.name), a.id;

-- name: SetAppOpen :exec
UPDATE apps SET open = $2, default_role = $3 WHERE id = $1;

-- name: AddAppSecret :one
INSERT INTO app_secrets (app_id, secret_hash) VALUES ($1, $2) RETURNING id, created_at;

-- name: ListAppSecrets :many
SELECT id, created_at FROM app_secrets WHERE app_id = $1 ORDER BY created_at, id;

-- name: ListAppSecretHashes :many
SELECT secret_hash FROM app_secrets WHERE app_id = $1;

-- name: DeleteAppSecret :execrows
DELETE FROM app_secrets WHERE app_id = $1 AND id = $2;

-- name: DeleteAppSecrets :exec
DELETE FROM app_secrets WHERE app_id = $1;

-- name: AddAppRedirectURI :exec
INSERT INTO app_redirect_uris (app_id, kind, uri) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: DeleteAppRedirectURIs :exec
DELETE FROM app_redirect_uris WHERE app_id = $1;

-- name: ListAppRoles :many
-- Leaves out a removed role once nobody has it.
SELECT r.* FROM app_roles r
JOIN apps a ON a.id = r.app_id
WHERE (sqlc.narg('app_id')::uuid IS NULL OR r.app_id = sqlc.narg('app_id')::uuid)
    AND (r.removed_at IS NULL OR r.key = a.default_role
        OR EXISTS (SELECT 1 FROM app_user_roles ur WHERE ur.app_id = r.app_id AND ur.role = r.key)
        OR EXISTS (SELECT 1 FROM app_group_access ga WHERE ga.app_id = r.app_id AND ga.role = r.key))
ORDER BY r.app_id, r.removed_at IS NOT NULL, r.position, r.key;

-- name: SaveAppRole :exec
INSERT INTO app_roles (app_id, key, label, permissions, position) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (app_id, key) DO UPDATE
SET label = excluded.label, permissions = excluded.permissions, position = excluded.position, removed_at = NULL;

-- name: RemoveAppRoles :exec
-- Removes every role that isn't in keys.
UPDATE app_roles SET removed_at = now()
WHERE app_id = @app_id AND removed_at IS NULL AND NOT key = ANY(@keys::text[]);

-- name: DeleteUnusedRoles :exec
-- Otherwise an app that keeps renaming its roles would leave them all behind.
DELETE FROM app_roles r
WHERE r.app_id = $1 AND r.removed_at IS NOT NULL
    AND r.key IS DISTINCT FROM (SELECT a.default_role FROM apps a WHERE a.id = r.app_id)
    AND NOT EXISTS (SELECT 1 FROM app_user_roles ur WHERE ur.app_id = r.app_id AND ur.role = r.key)
    AND NOT EXISTS (SELECT 1 FROM app_group_access ga WHERE ga.app_id = r.app_id AND ga.role = r.key);

-- name: MarkAppRolesSent :exec
UPDATE apps SET roles_sent_at = now() WHERE id = $1;
