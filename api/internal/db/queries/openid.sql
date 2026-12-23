-- name: CreateAuthRequest :one
INSERT INTO auth_requests (
    app_id, redirect_uri, response_mode, scopes, state, nonce, code_challenge,
    login_hint, silent, user_hint, signed_in_after, expires_at
) VALUES (
    @app_id, @redirect_uri, @response_mode, @scopes, @state, @nonce, @code_challenge,
    @login_hint, @silent, sqlc.narg('user_hint'),
    now() - make_interval(secs => sqlc.narg('max_age')::float8),
    now() + make_interval(secs => @ttl_seconds::float8)
)
RETURNING *;

-- name: GetOpenAuthRequest :one
-- Returns a request nobody has signed in for yet.
SELECT * FROM auth_requests WHERE id = $1 AND app_session_id IS NULL AND expires_at > now();

-- name: GetWaitingApp :one
SELECT a.* FROM auth_requests r JOIN apps a ON a.id = r.app_id
WHERE r.id = $1 AND r.app_session_id IS NULL AND r.expires_at > now();

-- name: FinishAuthRequest :execrows
UPDATE auth_requests SET app_session_id = @app_session_id::uuid
WHERE id = @id AND app_session_id IS NULL AND expires_at > now();

-- name: DeleteAuthRequest :exec
DELETE FROM auth_requests WHERE id = $1;

-- name: DeleteOldAuthRequests :exec
-- A request someone signed in for stays for another hour, to notice its code
-- being used again. Skipping locked rows keeps this from deadlocking with a
-- sign-in that is ending.
DELETE FROM auth_requests WHERE id IN (
    SELECT id FROM auth_requests
    WHERE expires_at < now() AND (app_session_id IS NULL OR expires_at < now() - interval '1 hour')
    ORDER BY expires_at LIMIT 100
    FOR UPDATE SKIP LOCKED
);

-- name: SaveAuthCode :execrows
UPDATE auth_requests
SET code_hash = @code_hash::bytea, code_expires_at = now() + make_interval(secs => @ttl_seconds::float8)
WHERE id = @id AND app_session_id IS NOT NULL AND code_hash IS NULL;

-- name: UseAuthCode :one
-- Returns no row for a code that is unknown, expired, already used, or another
-- app's.
UPDATE auth_requests SET code_used_at = now()
WHERE code_hash = @code_hash::bytea AND app_id = @app_id AND code_used_at IS NULL AND code_expires_at > now()
RETURNING *;

-- name: EndReusedCodeSignIn :execrows
DELETE FROM app_sessions
WHERE id = (
    SELECT r.app_session_id FROM auth_requests r
    WHERE r.code_hash = @code_hash::bytea AND r.app_id = @app_id AND r.code_used_at IS NOT NULL
);

-- name: CreateAppSession :one
INSERT INTO app_sessions (session_id, app_id, scopes, signed_in_at, method, roles)
SELECT s.id, x.app_id, @scopes, s.signed_in_at, s.method, x.roles FROM sessions s
JOIN app_access x ON x.app_id = @app_id AND x.user_id = s.user_id
WHERE s.id = @session_id AND s.signed_in_at = @signed_in_at
RETURNING *;

-- name: DeleteExtraAppSessions :exec
-- Nothing else removes these before the session ends. The app doesn't have to be
-- told, since the newest ones stay.
DELETE FROM app_sessions WHERE id IN (
    SELECT a.id FROM app_sessions a WHERE a.id IN (
        SELECT o.id FROM app_sessions o WHERE o.session_id = @session_id AND o.app_id = @app_id
        ORDER BY o.created_at DESC OFFSET @keep::int
    ) FOR UPDATE SKIP LOCKED
);

-- name: GetAppSession :one
-- Returns no row once the session has ended or the person can't use the app.
SELECT sqlc.embed(a), s.user_id, x.roles FROM app_sessions a
JOIN sessions s ON s.id = a.session_id
JOIN app_access x ON x.app_id = a.app_id AND x.user_id = s.user_id
WHERE a.id = $1 AND s.expires_at > now() AND x.allowed;

-- name: LockAppSession :one
-- Taken before touching a sign-in's tokens. Ending the sign-in locks this row
-- first too, so the two can't deadlock.
SELECT id FROM app_sessions WHERE id = $1 FOR UPDATE;

-- name: DeleteAppSession :exec
DELETE FROM app_sessions WHERE id = $1;

-- name: DeleteAppSessions :exec
-- Signs a session out of one app.
DELETE FROM app_sessions WHERE session_id = $1 AND app_id = $2;

-- name: CreateAccessToken :one
INSERT INTO access_tokens (app_session_id, scopes, expires_at)
VALUES (@app_session_id, @scopes, now() + make_interval(secs => @ttl_seconds::float8))
RETURNING id, expires_at;

-- name: GetAccessTokenUser :one
SELECT sqlc.embed(u), a.app_id, t.scopes, x.roles FROM access_tokens t
JOIN app_sessions a ON a.id = t.app_session_id
JOIN sessions s ON s.id = a.session_id
JOIN users u ON u.id = s.user_id
JOIN app_access x ON x.app_id = a.app_id AND x.user_id = u.id
WHERE t.id = $1 AND t.expires_at > now() AND s.expires_at > now() AND x.allowed;

-- name: DeleteAppAccessToken :exec
DELETE FROM access_tokens t USING app_sessions a
WHERE t.id = @id AND a.id = t.app_session_id AND a.app_id = @app_id;

-- name: DeleteExpiredAccessTokens :exec
DELETE FROM access_tokens WHERE id IN (
    SELECT id FROM access_tokens WHERE expires_at <= now() FOR UPDATE SKIP LOCKED
);

-- name: CreateRefreshToken :exec
INSERT INTO refresh_tokens (token_hash, app_session_id, parent_hash) VALUES ($1, $2, $3);

-- name: CountRecentRefreshTokens :one
SELECT count(*) FROM refresh_tokens WHERE app_session_id = $1 AND created_at > now() - interval '1 hour';

-- name: GetRefreshTokenAppSession :one
SELECT app_session_id FROM refresh_tokens WHERE token_hash = $1;

-- name: LockRefreshToken :one
SELECT (replaced_at IS NOT NULL)::bool AS replaced,
    coalesce(replaced_at > now() - make_interval(secs => @grace_seconds::float8), false)::bool AS in_grace
FROM refresh_tokens
WHERE token_hash = @token_hash
FOR UPDATE;

-- name: ReplaceRefreshToken :exec
UPDATE refresh_tokens SET replaced_at = now() WHERE token_hash = $1;

-- name: DropUnusedRefreshTokens :execrows
-- Rules out the tokens that replaced this one and were never used. Using one
-- after this counts as reuse.
UPDATE refresh_tokens SET replaced_at = '-infinity' WHERE parent_hash = $1 AND replaced_at IS NULL;

-- name: LockSigningKeys :exec
-- Held while deciding whether a new key is due, so only one is made.
LOCK TABLE signing_keys IN EXCLUSIVE MODE;

-- name: ListSigningKeys :many
SELECT * FROM signing_keys ORDER BY active_at DESC, id;

-- name: CreateSigningKey :one
INSERT INTO signing_keys (id, private_key, active_at)
VALUES (@id, @private_key, now() + make_interval(secs => @wait_seconds::float8))
RETURNING *;

-- name: DeleteSigningKey :exec
DELETE FROM signing_keys WHERE id = $1;

-- name: DeleteSigningKeys :execrows
DELETE FROM signing_keys;

-- name: EndLostAppSessions :exec
-- Signs people out of the apps they can no longer use, or have lost a role in,
-- and has the apps told. An app may only look at roles when someone signs in.
WITH lost AS (
    SELECT a.id, a.app_id, a.session_id, s.user_id FROM app_sessions a
    JOIN sessions s ON s.id = a.session_id
    JOIN app_access x ON x.app_id = a.app_id AND x.user_id = s.user_id
    WHERE NOT x.allowed OR NOT a.roles <@ x.roles
), ended AS (
    DELETE FROM app_sessions WHERE id IN (SELECT id FROM lost)
)
INSERT INTO sign_outs (app_id, user_id, session_id)
SELECT DISTINCT l.app_id, l.user_id, l.session_id
FROM lost l JOIN apps ON apps.id = l.app_id
WHERE apps.backchannel_logout_uri <> '';

-- name: SaveAppSessionRoles :exec
-- Keeps up with roles people gain, so that losing them again is noticed.
UPDATE app_sessions a SET roles = x.roles
FROM sessions s, app_access x
WHERE s.id = a.session_id AND x.app_id = a.app_id AND x.user_id = s.user_id AND a.roles <> x.roles;

-- name: TakeSignOuts :many
DELETE FROM sign_outs RETURNING app_id, user_id, session_id;
