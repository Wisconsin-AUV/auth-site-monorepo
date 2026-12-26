-- +goose Up
-- Where an app is told that someone was signed out. Empty if it can't be.
ALTER TABLE apps ADD COLUMN backchannel_logout_uri text NOT NULL DEFAULT '';

-- Sign-outs no job has picked up yet. Each is saved with the change that caused
-- it, so an app hears of exactly the ones that happened.
CREATE TABLE sign_outs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    -- Not foreign keys, since both can be gone before the app hears of it.
    user_id uuid NOT NULL,
    session_id uuid NOT NULL
);

-- A trigger, because sessions end in many places, and some only when Postgres
-- deletes them along with their user.
-- +goose StatementBegin
CREATE FUNCTION record_sign_outs() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO sign_outs (app_id, user_id, session_id)
    SELECT DISTINCT a.id, OLD.user_id, OLD.id
    FROM app_sessions s JOIN apps a ON a.id = s.app_id
    WHERE s.session_id = OLD.id AND a.backchannel_logout_uri <> '';
    RETURN OLD;
END
$$;
-- +goose StatementEnd

-- Before, while the session's app_sessions are still there.
CREATE TRIGGER sessions_sign_out BEFORE DELETE ON sessions
FOR EACH ROW EXECUTE FUNCTION record_sign_outs();

-- A key is published before it signs anything, so apps have it by then.
ALTER TABLE signing_keys ADD COLUMN active_at timestamptz;
UPDATE signing_keys SET active_at = created_at;
ALTER TABLE signing_keys ALTER COLUMN active_at SET NOT NULL;

-- +goose Down
ALTER TABLE signing_keys DROP COLUMN active_at;
DROP TRIGGER sessions_sign_out ON sessions;
DROP FUNCTION record_sign_outs;
DROP TABLE sign_outs;
ALTER TABLE apps DROP COLUMN backchannel_logout_uri;
