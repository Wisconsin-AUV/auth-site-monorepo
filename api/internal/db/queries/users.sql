-- name: CreateUser :one
INSERT INTO users (name, username, email, admin) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: AdminExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE admin AND NOT disabled);

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByLogin :one
SELECT * FROM users WHERE username = sqlc.arg('login')::text OR email = sqlc.arg('login')::text;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: UsernameExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE username = $1);

-- name: ListUsers :many
SELECT sqlc.embed(u),
    EXISTS (SELECT 1 FROM passwords p WHERE p.user_id = u.id) AS has_password,
    EXISTS (SELECT 1 FROM identities i WHERE i.user_id = u.id AND i.provider = 'slack') AS slack_linked,
    (SELECT count(*) FROM sessions s WHERE s.user_id = u.id AND s.expires_at > now())::int AS active_sessions
FROM users u
ORDER BY u.created_at, u.id;

-- name: UpdateUserProfile :one
UPDATE users
SET name = $2, username = $3, email = $4,
    email_verified_at = CASE WHEN email = $4 THEN email_verified_at END
WHERE id = $1
RETURNING *;

-- name: SetUserAdmin :one
UPDATE users SET admin = $2 WHERE id = $1 RETURNING *;

-- name: SetUserDisabled :one
UPDATE users SET disabled = $2 WHERE id = $1 RETURNING *;

-- name: TouchLogin :exec
UPDATE users SET last_login_at = now() WHERE id = $1;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at, ip, user_agent, method) VALUES ($1, $2, $3, $4, $5, $6);

-- name: RenewSession :execrows
-- Signs the same person in again on the session with old_token_hash.
UPDATE sessions
SET token_hash = @token_hash, expires_at = @expires_at, ip = @ip, user_agent = @user_agent,
    method = @method, signed_in_at = now(), last_seen_at = now()
WHERE token_hash = @old_token_hash AND user_id = @user_id;

-- name: LookupSession :one
-- Returns the session with its active user. A session not seen for five minutes is
-- marked seen in the same statement, so most requests don't write.
WITH seen AS (
    UPDATE sessions
    SET last_seen_at = now(), ip = CASE WHEN @ip::text = '' THEN sessions.ip ELSE @ip::text END
    WHERE sessions.token_hash = @token_hash
        AND sessions.expires_at > now()
        AND sessions.last_seen_at < now() - interval '5 minutes'
)
SELECT sqlc.embed(u), s.id, s.signed_in_at, s.method FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND NOT u.disabled;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= now();

-- name: VerifyUserEmail :one
UPDATE users SET email = $2, email_verified_at = now(), pending_email = NULL WHERE id = $1 RETURNING *;

-- name: SetPendingEmail :one
UPDATE users SET pending_email = $2 WHERE id = $1 RETURNING *;

-- name: EmailInUse :one
SELECT EXISTS (SELECT 1 FROM users WHERE email = $1 AND id <> $2);

-- name: MarkEmailVerified :one
UPDATE users SET email_verified_at = coalesce(email_verified_at, now()) WHERE id = $1 RETURNING *;

-- name: EndUserSessions :execrows
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteUserEmailCodes :exec
DELETE FROM email_codes WHERE user_id = $1;
