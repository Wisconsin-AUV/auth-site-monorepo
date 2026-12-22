-- name: CreateApp :one
INSERT INTO apps (name, require_pkce) VALUES ($1, $2) RETURNING *;

-- name: GetApp :one
SELECT sqlc.embed(a),
    ARRAY(SELECT uri FROM app_redirect_uris WHERE app_id = a.id AND kind = 'sign_in')::text[] AS sign_in_uris,
    ARRAY(SELECT uri FROM app_redirect_uris WHERE app_id = a.id AND kind = 'sign_out')::text[] AS sign_out_uris
FROM apps a
WHERE a.id = $1;

-- name: AddAppSecret :exec
INSERT INTO app_secrets (app_id, secret_hash) VALUES ($1, $2);

-- name: ListAppSecretHashes :many
SELECT secret_hash FROM app_secrets WHERE app_id = $1;

-- name: AddAppRedirectURI :exec
INSERT INTO app_redirect_uris (app_id, kind, uri) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;
