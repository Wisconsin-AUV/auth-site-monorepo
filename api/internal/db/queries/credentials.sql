-- name: GetPasswordHash :one
SELECT hash FROM passwords WHERE user_id = $1;

-- name: SetPassword :exec
INSERT INTO passwords (user_id, hash) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET hash = excluded.hash, updated_at = now();

-- name: DeletePassword :exec
DELETE FROM passwords WHERE user_id = $1;

-- name: GetUserByIdentity :one
SELECT u.* FROM users u
JOIN identities i ON i.user_id = u.id
WHERE i.provider = $1 AND i.subject = $2;

-- name: AddIdentity :exec
INSERT INTO identities (provider, subject, user_id) VALUES ($1, $2, $3);

-- name: GetUserDetails :one
SELECT
    is_admin(@user_id) AS admin,
    EXISTS (SELECT 1 FROM passwords p WHERE p.user_id = @user_id) AS has_password,
    EXISTS (SELECT 1 FROM identities i WHERE i.user_id = @user_id AND i.provider = 'slack') AS slack_linked,
    EXISTS (SELECT 1 FROM passkeys k WHERE k.user_id = @user_id) AS has_passkey;
