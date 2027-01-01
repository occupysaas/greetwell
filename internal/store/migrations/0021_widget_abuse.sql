ALTER TABLE sign_in_attempts ADD COLUMN ends timestamptz,
    ALTER COLUMN failures TYPE bigint;
UPDATE sign_in_attempts SET ends = since + interval '15 minutes';
ALTER TABLE sign_in_attempts ALTER COLUMN ends SET NOT NULL;
DROP INDEX sign_in_attempts_since;
CREATE INDEX sign_in_attempts_ends ON sign_in_attempts (ends);

CREATE TABLE widget_key (key bytea NOT NULL);
CREATE UNIQUE INDEX widget_key_one ON widget_key ((true));

CREATE TABLE visitor_networks (
    contact_id text PRIMARY KEY REFERENCES contacts ON DELETE CASCADE,
    network bytea NOT NULL,
    mark text NOT NULL,
    at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE network_blocks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    network bytea NOT NULL,
    contact_id text REFERENCES contacts ON DELETE SET NULL,
    by bigint REFERENCES users (number) ON DELETE SET NULL,
    since timestamptz NOT NULL,
    until timestamptz NOT NULL,
    UNIQUE (network, contact_id)
);

ALTER TABLE conversations ADD COLUMN widget_anonymous boolean NOT NULL DEFAULT false;
UPDATE conversations SET widget_anonymous = true WHERE from_widget;
CREATE INDEX conversations_widget_anonymous ON conversations (created_at) WHERE widget_anonymous;

ALTER TABLE notifications ALTER COLUMN conversation_id DROP NOT NULL,
    ALTER COLUMN part_id DROP NOT NULL,
    DROP CONSTRAINT notifications_kind_check,
    ADD CHECK (kind IN ('assignment', 'mention', 'message', 'unassigned', 'due', 'flood')),
    ADD CHECK ((conversation_id IS NULL) = (kind = 'flood')),
    ADD CHECK ((part_id IS NULL) = (kind = 'flood'));
ALTER TABLE notification_settings DROP CONSTRAINT notification_settings_kind_check,
    ADD CHECK (kind IN ('assignment', 'mention', 'message', 'unassigned', 'due', 'flood'));

CREATE TABLE widget_flood (reported_at timestamptz);
CREATE UNIQUE INDEX widget_flood_one ON widget_flood ((true));
INSERT INTO widget_flood DEFAULT VALUES;
