-- +goose Up
-- Codes are too long to guess, so wrong guesses don't use them up.
ALTER TABLE email_codes DROP COLUMN attempts;

-- +goose Down
ALTER TABLE email_codes ADD COLUMN attempts int NOT NULL DEFAULT 0;
