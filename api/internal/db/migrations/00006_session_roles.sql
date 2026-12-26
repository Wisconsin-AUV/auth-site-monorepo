-- +goose Up
-- The roles the app was told, to sign the person out of it if they lose one.
ALTER TABLE app_sessions ADD COLUMN roles text[] NOT NULL DEFAULT '{}';
UPDATE app_sessions a SET roles = x.roles
FROM sessions s, app_access x
WHERE s.id = a.session_id AND x.app_id = a.app_id AND x.user_id = s.user_id;

-- +goose Down
ALTER TABLE app_sessions DROP COLUMN roles;
