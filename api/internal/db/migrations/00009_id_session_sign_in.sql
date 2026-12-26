-- +goose Up
-- Which of the session's sign-ins this comes from. It ends at the next one.
-- Everyone gets a new one by themselves when they open the account pages.
DELETE FROM id_sessions;
ALTER TABLE id_sessions ADD COLUMN signed_in_at timestamptz NOT NULL;

-- +goose Down
ALTER TABLE id_sessions DROP COLUMN signed_in_at;
