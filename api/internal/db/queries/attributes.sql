-- name: ListAttributes :many
SELECT sqlc.embed(a), (SELECT count(*) FROM user_attributes v WHERE v.attribute_id = a.id)::int AS user_count
FROM attributes a
ORDER BY a.created_at, a.id;

-- name: LockAttributes :many
-- Taken before saving values, so a choice can't be removed while it is being
-- picked.
SELECT * FROM attributes ORDER BY id FOR SHARE;

-- name: LockAttribute :one
SELECT * FROM attributes WHERE id = $1 FOR UPDATE;

-- name: CreateAttribute :one
INSERT INTO attributes (key, label, description, type, choices, shared)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: UpdateAttribute :one
UPDATE attributes SET label = $2, description = $3, choices = $4, shared = $5
WHERE id = $1 RETURNING *;

-- name: DeleteAttribute :exec
DELETE FROM attributes WHERE id = $1;

-- name: ListUsedChoices :many
-- The choices someone has, or would get by signing up.
SELECT DISTINCT (v.value #>> '{}')::text AS choice FROM (
    SELECT u.value FROM user_attributes u WHERE u.attribute_id = @attribute_id
    UNION ALL
    SELECT i.value FROM invite_attributes i JOIN invites ON invites.id = i.invite_id
    WHERE i.attribute_id = @attribute_id
        AND invites.revoked_at IS NULL AND invites.expires_at > now() AND invites.uses < invites.max_uses
    UNION ALL
    SELECT e.value FROM approved_email_attributes e JOIN approved_emails ON approved_emails.email = e.email
    WHERE e.attribute_id = @attribute_id AND approved_emails.used_at IS NULL
) v
ORDER BY choice;

-- name: ListUserAttributes :many
-- One person's values, or everyone's.
SELECT v.* FROM user_attributes v JOIN attributes a ON a.id = v.attribute_id
WHERE sqlc.narg('user_id')::uuid IS NULL OR v.user_id = sqlc.narg('user_id')::uuid
ORDER BY v.user_id, a.created_at, a.id;

-- name: ListSharedAttributes :many
SELECT a.key, v.value FROM user_attributes v JOIN attributes a ON a.id = v.attribute_id
WHERE v.user_id = $1 AND a.shared;

-- name: SetUserAttribute :exec
INSERT INTO user_attributes (user_id, attribute_id, value) VALUES ($1, $2, $3)
ON CONFLICT (user_id, attribute_id) DO UPDATE SET value = excluded.value;

-- name: ClearUserAttribute :exec
DELETE FROM user_attributes WHERE user_id = $1 AND attribute_id = $2;

-- name: AddInviteAttribute :exec
INSERT INTO invite_attributes (invite_id, attribute_id, value) VALUES ($1, $2, $3);

-- name: ListInviteAttributes :many
SELECT v.* FROM invite_attributes v JOIN attributes a ON a.id = v.attribute_id
WHERE v.invite_id = ANY(@invite_ids::bigint[])
ORDER BY a.created_at, a.id;

-- name: CopyInviteAttributes :many
WITH copied AS (
    INSERT INTO user_attributes (user_id, attribute_id, value)
    SELECT @user_id, attribute_id, value FROM invite_attributes WHERE invite_id = @invite_id
    RETURNING attribute_id, value
)
SELECT a.label, c.value FROM copied c JOIN attributes a ON a.id = c.attribute_id
ORDER BY a.created_at, a.id;

-- name: AddApprovedEmailAttribute :exec
INSERT INTO approved_email_attributes (email, attribute_id, value) VALUES ($1, $2, $3);

-- name: ClearApprovedEmailAttributes :exec
DELETE FROM approved_email_attributes WHERE email = $1;

-- name: ListApprovedEmailAttributes :many
SELECT v.* FROM approved_email_attributes v JOIN attributes a ON a.id = v.attribute_id
ORDER BY a.created_at, a.id;

-- name: CopyApprovedEmailAttributes :many
WITH copied AS (
    INSERT INTO user_attributes (user_id, attribute_id, value)
    SELECT @user_id, attribute_id, value FROM approved_email_attributes WHERE email = @email
    RETURNING attribute_id, value
)
SELECT a.label, c.value FROM copied c JOIN attributes a ON a.id = c.attribute_id
ORDER BY a.created_at, a.id;
