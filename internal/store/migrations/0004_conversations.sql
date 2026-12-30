CREATE TABLE conversations (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title         text CHECK (title <> ''), -- for teammates
    subject       text NOT NULL DEFAULT '',
    delivered_as  text NOT NULL CHECK (delivered_as IN ('customer_initiated', 'admin_initiated')),
    state         text NOT NULL CHECK (state IN ('open', 'closed', 'snoozed')),
    snoozed_until timestamptz,
    waiting_since timestamptz,
    read          boolean NOT NULL DEFAULT false,
    priority      boolean NOT NULL DEFAULT false,
    assignee      bigint REFERENCES users (number) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((state = 'snoozed') = (snoozed_until IS NOT NULL))
);
CREATE INDEX conversations_assignee ON conversations (assignee);
CREATE INDEX conversations_snoozed ON conversations (snoozed_until) WHERE state = 'snoozed';

CREATE TABLE conversation_contacts (
    conversation_id bigint NOT NULL REFERENCES conversations ON DELETE CASCADE,
    contact_id      text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    added_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, contact_id)
);
CREATE INDEX conversation_contacts_contact ON conversation_contacts (contact_id, conversation_id);

-- Everything that was written or done. The message that began a conversation has the
-- kind source. public says whether customers may see it: a note is never public.
CREATE TABLE conversation_parts (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id bigint NOT NULL REFERENCES conversations ON DELETE CASCADE,
    kind            text NOT NULL CHECK (kind IN ('source', 'comment', 'note', 'quick_reply', 'open', 'close', 'snoozed',
                        'assignment', 'assign_and_reopen', 'participant_added', 'participant_removed')),
    public          boolean NOT NULL CHECK (NOT public OR kind IN ('source', 'comment', 'quick_reply', 'open', 'close')),
    author_type     text NOT NULL CHECK (author_type IN ('user', 'lead', 'admin', 'bot')),
    contact_id      text REFERENCES contacts ON DELETE SET NULL,
    admin           bigint REFERENCES users (number) ON DELETE SET NULL,
    body            text, -- cleaned by internal/richtext
    body_text       text,
    options         jsonb, -- the quick replies that a teammate offers
    choice          text,  -- the one that the contact took
    assigned_to     bigint REFERENCES users (number) ON DELETE SET NULL,
    state           text NOT NULL,
    redacted        boolean NOT NULL DEFAULT false,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX conversation_parts_conversation ON conversation_parts (conversation_id, created_at, id);
CREATE UNIQUE INDEX conversation_parts_source ON conversation_parts (conversation_id) WHERE kind = 'source';
CREATE INDEX conversation_parts_contact ON conversation_parts (contact_id);

-- What is private stays private, whatever the code does later.
CREATE FUNCTION keep_private() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind <> OLD.kind OR (NEW.public AND NOT OLD.public) THEN
        RAISE EXCEPTION 'a part of a conversation can''t change its kind or become public';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER keep_private BEFORE UPDATE ON conversation_parts FOR EACH ROW EXECUTE FUNCTION keep_private();

CREATE TABLE conversation_files (
    id           text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{24}$'),
    part_id      bigint NOT NULL REFERENCES conversation_parts ON DELETE CASCADE,
    position     integer NOT NULL,
    name         text NOT NULL,
    content_type text NOT NULL,
    width        integer,
    height       integer,
    data         bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
-- Pictures and most documents are compressed already.
ALTER TABLE conversation_files ALTER COLUMN data SET STORAGE EXTERNAL;
CREATE INDEX conversation_files_part ON conversation_files (part_id, position);

-- The only source for anything that is sent or shown to customers: the widget, email and
-- webhooks. It doesn't check whose conversation it is.
CREATE VIEW customer_parts AS
    SELECT p.id, p.conversation_id, p.kind, p.author_type, p.contact_id, u.name AS admin_name, p.body, p.body_text, p.options, p.choice, p.redacted, p.created_at
    FROM conversation_parts p LEFT JOIN users u ON u.number = p.admin
    WHERE p.public AND p.kind IN ('source', 'comment', 'quick_reply', 'open', 'close');
CREATE VIEW customer_files AS
    SELECT f.* FROM conversation_files f JOIN customer_parts p ON p.id = f.part_id;

-- A conversation goes with the last contact in it.
CREATE FUNCTION forget_conversations() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- Two of its contacts could go at the same moment.
    PERFORM FROM conversations WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = OLD.id) ORDER BY id FOR UPDATE;
    DELETE FROM conversations c WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = OLD.id)
        AND NOT EXISTS (SELECT FROM conversation_contacts o WHERE o.conversation_id = c.id AND o.contact_id <> OLD.id);
    RETURN OLD;
END $$;
CREATE TRIGGER forget_conversations BEFORE DELETE ON contacts FOR EACH ROW EXECUTE FUNCTION forget_conversations();

CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON conversations
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation', 'id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON conversation_parts
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation', 'conversation_id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON conversation_contacts
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation', 'conversation_id', 'contact', 'contact_id');
