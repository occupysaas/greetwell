-- Who exported, deleted or changed access. See internal/audit. It has no names of customers:
-- what is left of a deleted contact is the id.
CREATE TABLE log (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at      timestamptz NOT NULL DEFAULT now(),
    person  bigint, -- the number of a teammate. NULL for the command line and the server itself
    source  text NOT NULL CHECK (source IN ('app', 'token', 'command', 'server')),
    token   text,   -- the name of the API token
    action  text NOT NULL CHECK (action <> ''),
    subject text,   -- the id of what it is about
    label   text,   -- its name then, never for contacts, conversations and companies
    count   integer,
    changes jsonb NOT NULL DEFAULT '[]' -- of {"field", "before", "after"}
);
CREATE INDEX log_at ON log (at);
CREATE INDEX log_person ON log (person, id);

CREATE FUNCTION keep_log() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.at < now() - interval '2 years' THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'the log can''t be changed';
END $$;
CREATE TRIGGER keep_log BEFORE UPDATE OR DELETE ON log FOR EACH ROW EXECUTE FUNCTION keep_log();
CREATE TRIGGER keep_all BEFORE TRUNCATE ON log FOR EACH STATEMENT EXECUTE FUNCTION keep_log();

-- How long conversations are kept after they were closed. One row. See internal/retention.
CREATE TABLE retention (
    only_one   boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    days       integer CHECK (days BETWEEN 30 AND 3650), -- NULL is forever
    changed_at timestamptz NOT NULL DEFAULT now(),
    deleted    integer NOT NULL DEFAULT 0, -- since the last entry in the log
    logged_at  timestamptz                 -- when that was
);
INSERT INTO retention DEFAULT VALUES;

-- A conversation goes with the last contact in it. In the others, what the contact wrote is
-- removed, because it often says who they are.
CREATE OR REPLACE FUNCTION forget_conversations() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    theirs bigint[];
BEGIN
    -- Two of its contacts could go at the same moment.
    PERFORM FROM conversations WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = OLD.id
        UNION SELECT conversation_id FROM conversation_parts WHERE contact_id = OLD.id) ORDER BY id FOR UPDATE;
    DELETE FROM conversations c WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = OLD.id)
        AND NOT EXISTS (SELECT FROM conversation_contacts o WHERE o.conversation_id = c.id AND o.contact_id <> OLD.id);
    SELECT array_agg(p.id) INTO theirs FROM conversation_parts p WHERE p.contact_id = OLD.id
        AND (p.body IS NOT NULL OR p.choice IS NOT NULL OR p.kind = 'source' OR EXISTS (SELECT FROM conversation_files f WHERE f.part_id = p.id));
    IF theirs IS NOT NULL THEN
        DELETE FROM conversation_files WHERE part_id = ANY (theirs);
        DELETE FROM mentions WHERE part_id = ANY (theirs);
        DELETE FROM notifications WHERE part_id = ANY (theirs);
        UPDATE conversations SET subject = '' WHERE subject <> '' AND id IN (SELECT conversation_id FROM conversation_parts WHERE id = ANY (theirs) AND kind = 'source');
        UPDATE conversation_parts SET body = NULL, body_text = NULL, options = NULL, choice = NULL, redacted = true, updated_at = now() WHERE id = ANY (theirs);
    END IF;
    RETURN OLD;
END $$;
