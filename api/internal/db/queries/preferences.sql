-- name: LockPreferences :exec
-- Held while an app's list is checked against the others', so two apps can't
-- give a key different types at the same time.
SELECT pg_advisory_xact_lock(hashtext('app_preferences'));

-- name: ListAppPreferences :many
SELECT * FROM app_preferences WHERE app_id = $1 ORDER BY position;

-- name: ListOtherPreferenceTypes :many
-- What other apps say the type of each key is.
SELECT p.key, p.type, a.name AS app_name FROM app_preferences p JOIN apps a ON a.id = p.app_id
WHERE p.app_id <> @app_id AND p.key = ANY(@keys::text[])
ORDER BY p.key, a.created_at;

-- name: DeleteAppPreferences :exec
DELETE FROM app_preferences WHERE app_id = $1;

-- name: AddAppPreference :exec
INSERT INTO app_preferences (app_id, key, label, type, choices, default_value, position)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListUserAppPreferences :many
-- The preferences of every app someone can use.
SELECT sqlc.embed(p), sqlc.embed(a) FROM app_preferences p
JOIN apps a ON a.id = p.app_id
JOIN app_access x ON x.app_id = a.id AND x.user_id = @user_id
WHERE x.allowed
ORDER BY lower(a.name), a.id, p.position;

-- name: ListUserPreferences :many
SELECT * FROM user_preferences WHERE user_id = $1;

-- name: GetUserPreference :one
SELECT value FROM user_preferences WHERE user_id = $1 AND key = $2;

-- name: SetUserPreference :exec
INSERT INTO user_preferences (user_id, key, value) VALUES ($1, $2, $3)
ON CONFLICT (user_id, key) DO UPDATE SET value = excluded.value, updated_at = now();

-- name: ClearUserPreference :exec
DELETE FROM user_preferences WHERE user_id = $1 AND key = $2;
