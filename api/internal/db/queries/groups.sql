-- name: ListGroups :many
SELECT sqlc.embed(g), (SELECT count(*) FROM group_members m WHERE m.group_id = g.id)::int AS member_count
FROM groups g
ORDER BY lower(g.name);

-- name: GetGroup :one
SELECT * FROM groups WHERE id = $1;

-- name: ListUserGroups :many
SELECT g.* FROM groups g JOIN group_members m ON m.group_id = g.id
WHERE m.user_id = $1
ORDER BY lower(g.name);

-- name: ListGroupMembers :many
-- Who is in one group, or in every group.
SELECT m.group_id, u.id, u.name, u.username, u.email, u.disabled, u.created_at, m.added_at
FROM group_members m JOIN users u ON u.id = m.user_id
WHERE sqlc.narg('group_id')::uuid IS NULL OR m.group_id = sqlc.narg('group_id')::uuid
ORDER BY lower(u.name), u.id;

-- name: CreateGroup :one
INSERT INTO groups (name, description) VALUES ($1, $2) RETURNING *;

-- name: UpdateGroup :one
UPDATE groups SET name = $2, description = $3 WHERE id = $1 RETURNING *;

-- name: DeleteGroup :exec
DELETE FROM groups WHERE id = $1;

-- name: AddGroupMember :execrows
INSERT INTO group_members (group_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveGroupMember :execrows
DELETE FROM group_members WHERE group_id = $1 AND user_id = $2;
