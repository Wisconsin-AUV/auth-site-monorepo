-- +goose Up
-- When the person last typed their password on this browser, to make a
-- sensitive change. It's kept here because the account site can't change the
-- session it belongs to.
ALTER TABLE id_sessions ADD COLUMN confirmed_at timestamptz;

-- +goose Down
ALTER TABLE id_sessions DROP COLUMN confirmed_at;
