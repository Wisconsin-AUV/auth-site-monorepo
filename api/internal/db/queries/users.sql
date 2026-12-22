-- name: CreateUser :one
INSERT INTO users (name, username, email) VALUES ($1, $2, $3) RETURNING *;

-- name: CreateTestUser :one
INSERT INTO users (id, name, username, email, email_verified_at) VALUES ($1, $2, $3, $4, now()) RETURNING *;

-- name: ListUsedNames :many
SELECT name FROM users WHERE name = ANY(sqlc.arg('names')::text[]);

-- name: AdminExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE is_admin(id));

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: LockUser :one
-- Taken before starting a session, and before changing an email, a password, or
-- who can sign in. Otherwise a sign-in that has already checked the old
-- password could start a session just after a new one ended them all.
SELECT * FROM users WHERE id = $1 FOR NO KEY UPDATE;

-- name: SessionExists :one
SELECT EXISTS (SELECT 1 FROM sessions WHERE id = $1 AND user_id = $2);

-- name: GetUserByLogin :one
SELECT * FROM users WHERE username = sqlc.arg('login')::text OR email = sqlc.arg('login')::text;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: UsernameExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE username = $1);

-- name: ListUsers :many
SELECT sqlc.embed(u), is_admin(u.id) AS admin,
    EXISTS (SELECT 1 FROM passwords p WHERE p.user_id = u.id) AS has_password,
    EXISTS (SELECT 1 FROM identities i WHERE i.user_id = u.id AND i.provider = 'slack') AS slack_linked,
    EXISTS (SELECT 1 FROM passkeys k WHERE k.user_id = u.id) AS has_passkey,
    (SELECT count(*) FROM sessions s WHERE s.user_id = u.id AND s.expires_at > now())::int AS active_sessions
FROM users u
ORDER BY u.created_at, u.id;

-- name: UpdateUserProfile :one
UPDATE users
SET name = $2, username = $3, email = $4,
    email_verified_at = CASE WHEN email = $4 THEN email_verified_at END
WHERE id = $1
RETURNING *;

-- name: SetUserDisabled :one
UPDATE users SET disabled = $2 WHERE id = $1 RETURNING *;

-- name: TouchLogin :exec
UPDATE users SET last_login_at = now() WHERE id = $1;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at, ip, user_agent, method) VALUES ($1, $2, $3, $4, $5, $6);

-- name: CopySession :one
INSERT INTO sessions (token_hash, user_id, expires_at, ip, user_agent, method)
SELECT @token_hash, s.user_id, s.expires_at, s.ip, s.user_agent, s.method FROM sessions s WHERE s.id = @id
RETURNING sessions.id, sessions.signed_in_at;

-- name: RenewSession :execrows
-- Signs the same person in again on the session they have. Browsers have to
-- sign in to the account pages again after it.
UPDATE sessions
SET token_hash = @token_hash, expires_at = @expires_at, ip = @ip, user_agent = @user_agent,
    method = @method, signed_in_at = now(), last_seen_at = now()
WHERE id = @id AND user_id = @user_id;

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

-- name: CreateIDSession :execrows
-- Adds nothing if the session has ended, isn't this person's, or was signed in to
-- again since. ID tokens only have the second they signed in.
INSERT INTO id_sessions (token_hash, session_id, signed_in_at)
SELECT @token_hash, s.id, s.signed_in_at FROM sessions s
WHERE s.id = @session_id AND s.user_id = @user_id AND s.expires_at > now()
    AND date_trunc('second', s.signed_in_at) = date_trunc('second', @signed_in_at::timestamptz);

-- name: DeleteExtraIDSessions :exec
DELETE FROM id_sessions WHERE token_hash IN (
    SELECT i.token_hash FROM id_sessions i WHERE i.token_hash IN (
        SELECT o.token_hash FROM id_sessions o WHERE o.session_id = @session_id
        ORDER BY o.created_at DESC OFFSET @keep::int
    ) FOR UPDATE SKIP LOCKED
);

-- name: LookupIDSession :one
-- Returns the session behind a sign-in to the account pages, unless the person
-- can't use them or has signed in again since, as this could be a copy of the
-- cookie they had before. It is marked seen like in LookupSession.
WITH seen AS (
    UPDATE sessions
    SET last_seen_at = now(), ip = CASE WHEN @ip::text = '' THEN sessions.ip ELSE @ip::text END
    FROM id_sessions i
    WHERE i.token_hash = @token_hash AND sessions.id = i.session_id
        AND i.signed_in_at = sessions.signed_in_at
        AND sessions.expires_at > now()
        AND sessions.last_seen_at < now() - interval '5 minutes'
)
SELECT sqlc.embed(u), s.id, s.signed_in_at, i.confirmed_at, s.method, ('admin' = ANY (x.roles))::boolean AS admin
FROM id_sessions i
JOIN sessions s ON s.id = i.session_id
JOIN users u ON u.id = s.user_id
JOIN app_access x ON x.user_id = u.id
JOIN apps a ON a.id = x.app_id AND a.internal
WHERE i.token_hash = @token_hash AND i.signed_in_at = s.signed_in_at AND s.expires_at > now() AND x.allowed;

-- name: ConfirmIDSession :execrows
-- Under a new token, so that a copy of the old one isn't confirmed too.
UPDATE id_sessions SET confirmed_at = now(), token_hash = @new_hash WHERE token_hash = @token_hash;

-- name: DeleteIDSession :exec
DELETE FROM id_sessions WHERE token_hash = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteExtraSessions :exec
DELETE FROM sessions WHERE id IN (
    SELECT s.id FROM sessions s WHERE s.user_id = @user_id
    ORDER BY s.last_seen_at DESC, s.signed_in_at DESC OFFSET @keep::int
);

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= now();

-- name: VerifyUserEmail :one
UPDATE users SET email = $2, email_verified_at = now(), pending_email = NULL WHERE id = $1 RETURNING *;

-- name: SetPendingEmail :one
UPDATE users SET pending_email = $2 WHERE id = $1 RETURNING *;

-- name: EmailInUse :one
SELECT EXISTS (SELECT 1 FROM users WHERE email = $1 AND id <> $2);

-- name: MarkEmailVerified :one
-- Finds nobody if email isn't theirs anymore, since that is the one proven.
UPDATE users SET email_verified_at = coalesce(email_verified_at, now()) WHERE id = $1 AND email = $2 RETURNING *;

-- name: EndUserSessions :execrows
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteUserIdentities :exec
DELETE FROM identities WHERE user_id = $1;

-- name: DeleteUserEmailCodes :exec
DELETE FROM email_codes WHERE user_id = $1;
