-- +goose Up
-- What admins keep track of about people, such as a graduation year. Each team
-- makes up its own.
CREATE TABLE attributes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- What apps receive. It can't be changed, since they look values up by it.
    key text NOT NULL UNIQUE,
    label text NOT NULL,
    description text NOT NULL DEFAULT '',
    type text NOT NULL CHECK (type IN ('text', 'number', 'boolean', 'choice', 'date')),
    -- Only for a choice, in the order they're shown.
    choices text[] NOT NULL DEFAULT '{}',
    -- Apps receive it. Otherwise it stays in the admin panel.
    shared boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX attributes_label_key ON attributes (lower(label));

CREATE TABLE user_attributes (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    attribute_id uuid NOT NULL REFERENCES attributes (id) ON DELETE CASCADE,
    -- A string, number, or boolean, whichever its type is. Dates are strings.
    value jsonb NOT NULL,
    PRIMARY KEY (user_id, attribute_id)
);

CREATE INDEX user_attributes_attribute_id_idx ON user_attributes (attribute_id);

-- Copied to the accounts that sign up with the invite or the approved email.
CREATE TABLE invite_attributes (
    invite_id bigint NOT NULL REFERENCES invites (id) ON DELETE CASCADE,
    attribute_id uuid NOT NULL REFERENCES attributes (id) ON DELETE CASCADE,
    value jsonb NOT NULL,
    PRIMARY KEY (invite_id, attribute_id)
);

CREATE INDEX invite_attributes_attribute_id_idx ON invite_attributes (attribute_id);

CREATE TABLE approved_email_attributes (
    email text NOT NULL REFERENCES approved_emails (email) ON DELETE CASCADE,
    attribute_id uuid NOT NULL REFERENCES attributes (id) ON DELETE CASCADE,
    value jsonb NOT NULL,
    PRIMARY KEY (email, attribute_id)
);

CREATE INDEX approved_email_attributes_attribute_id_idx ON approved_email_attributes (attribute_id);

-- +goose Down
DROP TABLE approved_email_attributes;
DROP TABLE invite_attributes;
DROP TABLE user_attributes;
DROP TABLE attributes;
