-- +goose Up
-- The settings an app shares with the others, which it sends like its roles.
-- Apps that send the same key share one value for each person. The theme isn't
-- in here: every app has it.
CREATE TABLE app_preferences (
    app_id uuid NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    key text NOT NULL,
    label text NOT NULL,
    type text NOT NULL CHECK (type IN ('text', 'number', 'boolean', 'choice', 'date')),
    -- A list of {"value", "label"}, only for a choice.
    choices jsonb NOT NULL DEFAULT '[]',
    -- What the app uses for someone who hasn't picked. A JSON null for none.
    default_value jsonb NOT NULL DEFAULT 'null',
    position int NOT NULL,
    PRIMARY KEY (app_id, key)
);

CREATE INDEX app_preferences_key_idx ON app_preferences (key);

-- These stay when the last app with the key stops sending it, in case it comes
-- back.
CREATE TABLE user_preferences (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key text NOT NULL,
    value jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);

-- +goose Down
DROP TABLE user_preferences;
DROP TABLE app_preferences;
