-- name: GetAccess :one
SELECT * FROM app_access WHERE app_id = $1 AND user_id = $2;

-- name: ListUserAccess :many
SELECT sqlc.embed(a), sqlc.embed(x) FROM app_access x
JOIN apps a ON a.id = x.app_id
WHERE x.user_id = $1
ORDER BY a.internal, lower(a.name), a.id;

-- name: ListAppAccess :many
SELECT sqlc.embed(x), u.name, u.username, u.email, u.created_at FROM app_access x
JOIN users u ON u.id = x.user_id
WHERE x.app_id = $1
ORDER BY x.allowed DESC, lower(u.name), u.id;

-- name: ListGrants :many
-- What people's groups give them, for one person or in one app.
SELECT m.user_id, ga.app_id, ga.role, g.id, g.name FROM app_group_access ga
JOIN groups g ON g.id = ga.group_id
JOIN group_members m ON m.group_id = g.id
WHERE (sqlc.narg('user_id')::uuid IS NULL OR m.user_id = sqlc.narg('user_id')::uuid)
    AND (sqlc.narg('app_id')::uuid IS NULL OR ga.app_id = sqlc.narg('app_id')::uuid)
ORDER BY lower(g.name), g.id;

-- name: SaveUserAccess :exec
INSERT INTO app_user_access (app_id, user_id, allowed) VALUES ($1, $2, $3);

-- name: DeleteUserAccess :exec
DELETE FROM app_user_access WHERE app_id = $1 AND user_id = $2;

-- name: AddUserRole :exec
INSERT INTO app_user_roles (app_id, user_id, role) VALUES ($1, $2, $3);

-- name: SaveGroupAccess :exec
INSERT INTO app_group_access (app_id, group_id, role) VALUES ($1, $2, $3)
ON CONFLICT (app_id, group_id) DO UPDATE SET role = excluded.role;

-- name: DeleteGroupAccess :exec
DELETE FROM app_group_access WHERE app_id = $1 AND group_id = $2;

-- name: ListGroupAccess :many
-- What groups give, for one group, in one app, or both.
SELECT sqlc.embed(ga), sqlc.embed(a), g.name AS group_name,
    (SELECT count(*) FROM group_members m WHERE m.group_id = g.id)::int AS member_count
FROM app_group_access ga
JOIN apps a ON a.id = ga.app_id
JOIN groups g ON g.id = ga.group_id
WHERE (sqlc.narg('group_id')::uuid IS NULL OR ga.group_id = sqlc.narg('group_id')::uuid)
    AND (sqlc.narg('app_id')::uuid IS NULL OR ga.app_id = sqlc.narg('app_id')::uuid)
ORDER BY a.internal, lower(a.name), lower(g.name), g.id;

-- name: IsAdmin :one
SELECT is_admin($1);

-- name: ListAdminGrants :many
-- The IDs of everyone who is an admin, and of the open invites that would make
-- whoever uses them one.
SELECT id::text FROM users WHERE is_admin(id)
UNION ALL
SELECT i.id::text FROM invites i
WHERE i.revoked_at IS NULL AND i.expires_at > now() AND i.uses < i.max_uses
    AND EXISTS (
        SELECT 1 FROM invite_groups ig
        JOIN app_group_access ga ON ga.group_id = ig.group_id
        JOIN apps a ON a.id = ga.app_id
        WHERE ig.invite_id = i.id AND a.internal AND ga.role = 'admin'
    );

-- name: WaitForAdminInvites :exec
-- Waits for sign-ups that are using an invite to a group with admins. They
-- have its row locked.
SELECT i.id FROM invites i
WHERE i.revoked_at IS NULL AND EXISTS (
    SELECT 1 FROM invite_groups ig
    JOIN app_group_access ga ON ga.group_id = ig.group_id
    JOIN apps a ON a.id = ga.app_id
    WHERE ig.invite_id = i.id AND a.internal AND ga.role = 'admin'
)
ORDER BY i.id
FOR SHARE OF i;

-- name: RevokeLostInvites :many
-- Otherwise someone could leave themselves a way back in.
UPDATE invites i SET revoked_at = now() FROM users u
WHERE u.id = i.created_by AND i.revoked_at IS NULL AND i.expires_at > now() AND NOT is_admin(u.id)
RETURNING i.id, i.note, i.email, u.name AS creator_name;

-- name: GetOwnAccess :one
-- One person's own setting, whether or not it applies.
SELECT o.allowed,
    ARRAY(SELECT role FROM app_user_roles ur WHERE ur.app_id = o.app_id AND ur.user_id = o.user_id ORDER BY role)::text[] AS roles
FROM app_user_access o
WHERE o.app_id = $1 AND o.user_id = $2;

-- name: GetGroupAccess :one
SELECT * FROM app_group_access WHERE app_id = $1 AND group_id = $2;
