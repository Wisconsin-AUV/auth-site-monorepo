-- +goose Up
-- An invite ends when whoever made it is no longer an admin. These are from
-- before that rule.
UPDATE invites SET revoked_at = now()
WHERE revoked_at IS NULL AND expires_at > now() AND (created_by IS NULL OR NOT is_admin(created_by));

-- +goose Down
SELECT 1;
