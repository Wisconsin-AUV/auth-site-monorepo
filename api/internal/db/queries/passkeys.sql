-- name: CreatePasskeyRequest :one
INSERT INTO passkey_requests (user_id, data, expires_at)
VALUES (sqlc.narg('user_id')::uuid, @data, now() + make_interval(secs => @ttl_seconds::int))
RETURNING id;

-- name: TakePasskeyRequest :one
DELETE FROM passkey_requests
WHERE id = @id AND user_id IS NOT DISTINCT FROM sqlc.narg('user_id')::uuid AND expires_at > now()
RETURNING data;

-- name: DeleteExpiredPasskeyRequests :exec
DELETE FROM passkey_requests WHERE expires_at <= now();

-- name: CreatePasskey :one
INSERT INTO passkeys (user_id, credential_id, public_key, aaguid, transports, sign_count, backup_eligible, backed_up, user_agent)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListPasskeys :many
SELECT * FROM passkeys WHERE user_id = $1 ORDER BY created_at, id;

-- name: GetPasskeyByCredential :one
SELECT * FROM passkeys WHERE credential_id = $1;

-- name: UsePasskey :one
UPDATE passkeys SET sign_count = $2, backed_up = $3, last_used_at = now() WHERE id = $1 RETURNING *;

-- name: DeletePasskey :one
DELETE FROM passkeys WHERE id = $1 AND user_id = $2 RETURNING *;

-- name: DeleteUserPasskeys :exec
DELETE FROM passkeys WHERE user_id = $1;
