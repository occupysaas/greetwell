-- What someone should know about. There is one unread row for each conversation and kind:
-- if more happens, it moves to the top and counts. See internal/notifications.
CREATE TABLE notifications (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    person          bigint NOT NULL REFERENCES users (number) ON DELETE CASCADE,
    conversation_id bigint NOT NULL REFERENCES conversations ON DELETE CASCADE,
    kind            text NOT NULL CHECK (kind IN ('assignment', 'mention', 'message', 'unassigned')),
    part_id         bigint NOT NULL REFERENCES conversation_parts ON DELETE CASCADE, -- the newest
    count           integer NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    read_at         timestamptz,
    alert           boolean NOT NULL, -- false if it is only for the list
    email_at        timestamptz,      -- when to send the email, NULL if there is nothing to send
    emailed         boolean NOT NULL DEFAULT false, -- a sender took it. There is no second email
    email_attempts  integer NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX notifications_unread ON notifications (person, conversation_id, kind) WHERE read_at IS NULL;
CREATE INDEX notifications_page ON notifications (person, created_at, id);
CREATE INDEX notifications_conversation ON notifications (conversation_id);
CREATE INDEX notifications_part ON notifications (part_id);
CREATE INDEX notifications_email ON notifications (email_at) WHERE email_at IS NOT NULL;
CREATE INDEX notifications_old ON notifications (created_at);
-- Not for what only the emails change.
CREATE TRIGGER live AFTER INSERT OR DELETE OR UPDATE OF read_at, created_at ON notifications
    FOR EACH ROW EXECUTE FUNCTION live_changed('notification', 'person');

-- Only choices that differ from the usual ones.
CREATE TABLE notification_settings (
    person bigint NOT NULL REFERENCES users (number) ON DELETE CASCADE,
    kind   text NOT NULL CHECK (kind IN ('assignment', 'mention', 'message', 'unassigned')),
    choice text NOT NULL CHECK (choice IN ('all', 'list', 'off')),
    PRIMARY KEY (person, kind)
);

ALTER TABLE users ADD COLUMN language text, -- of emails. NULL until the app has said which one it uses
    ADD COLUMN emails boolean NOT NULL DEFAULT true;
