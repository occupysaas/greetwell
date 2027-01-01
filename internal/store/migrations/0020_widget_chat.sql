ALTER TABLE contacts ADD COLUMN email_typed boolean NOT NULL DEFAULT false;
ALTER TABLE conversation_parts ADD COLUMN by_email boolean NOT NULL DEFAULT false;
ALTER TABLE conversation_contacts ADD COLUMN seen_part bigint, ADD COLUMN seen_at timestamptz;
ALTER TABLE email_outbox ADD COLUMN contact_id text REFERENCES contacts ON DELETE SET NULL;
ALTER TABLE presence ADD COLUMN to_customer boolean NOT NULL DEFAULT false;

CREATE TABLE widget_messages (
    contact_id text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    sent_id text NOT NULL,
    part_id bigint NOT NULL REFERENCES conversation_parts ON DELETE CASCADE,
    PRIMARY KEY (contact_id, sent_id)
);

CREATE OR REPLACE FUNCTION keep_private() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind <> OLD.kind OR (NEW.public AND NOT OLD.public) OR NEW.by_email <> OLD.by_email THEN
        RAISE EXCEPTION 'a part cannot change kind, become public or change channel';
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE VIEW customer_parts AS
    SELECT p.id, p.conversation_id, p.kind, p.author_type, p.contact_id, u.name AS admin_name,
        p.body, p.body_text, p.options, p.choice, p.redacted, p.created_at, p.by_email
    FROM conversation_parts p LEFT JOIN users u ON u.number = p.admin
    WHERE p.public AND p.kind IN ('source', 'comment', 'quick_reply', 'open', 'close');

CREATE VIEW visitor_parts AS
    SELECT id, conversation_id, kind, author_type, contact_id, admin_name,
        CASE WHEN NOT by_email THEN body END AS body,
        CASE WHEN NOT by_email THEN body_text END AS body_text,
        CASE WHEN NOT by_email THEN options END AS options,
        CASE WHEN NOT by_email THEN choice END AS choice,
        redacted, created_at, by_email
    FROM customer_parts;

CREATE VIEW visitor_files AS
    SELECT f.* FROM customer_files f JOIN visitor_parts p ON p.id = f.part_id
    WHERE NOT p.by_email AND NOT p.redacted;

CREATE FUNCTION goes_by_email(conversation bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT by_email FROM customer_parts
        WHERE conversation_id = conversation AND author_type IN ('lead', 'user')
        ORDER BY id DESC LIMIT 1), false)
$$;

-- Check membership after choosing the writer. Never fall back to someone else.
CREATE FUNCTION answered_contact(part bigint) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT cc.contact_id FROM conversation_parts a
    JOIN conversation_contacts cc ON cc.conversation_id = a.conversation_id
    WHERE a.id = part AND cc.contact_id = (
        SELECT p.contact_id FROM customer_parts p WHERE p.conversation_id = a.conversation_id
            AND p.id < a.id AND p.author_type IN ('lead', 'user') ORDER BY p.id DESC LIMIT 1)
$$;

DROP TRIGGER live ON conversation_contacts;
CREATE TRIGGER live AFTER INSERT OR UPDATE OF conversation_id, contact_id, added_at OR DELETE ON conversation_contacts
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation', 'conversation_id', 'contact', 'contact_id');

CREATE FUNCTION visitor_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    chat bigint;
    who text;
BEGIN
    IF TG_TABLE_NAME = 'conversations' THEN
        chat := OLD.id;
    ELSE
        chat := coalesce(NEW.conversation_id, OLD.conversation_id);
        IF TG_TABLE_NAME = 'conversation_contacts' THEN
            who := coalesce(NEW.contact_id, OLD.contact_id);
        END IF;
    END IF;
    IF EXISTS (SELECT FROM conversations WHERE id = chat AND from_widget) THEN
        IF who IS NULL THEN
            PERFORM pg_notify('greetwell', 'visitor:' || contact_id) FROM conversation_contacts WHERE conversation_id = chat;
        ELSE
            PERFORM pg_notify('greetwell', 'visitor:' || who);
        END IF;
    END IF;
    RETURN coalesce(NEW, OLD);
END $$;

CREATE TRIGGER visitor_part AFTER INSERT OR UPDATE ON conversation_parts
    FOR EACH ROW WHEN (NEW.public) EXECUTE FUNCTION visitor_changed();
CREATE TRIGGER visitor_part_deleted AFTER DELETE ON conversation_parts
    FOR EACH ROW WHEN (OLD.public) EXECUTE FUNCTION visitor_changed();
CREATE TRIGGER visitor_contact AFTER INSERT OR UPDATE OR DELETE ON conversation_contacts
    FOR EACH ROW EXECUTE FUNCTION visitor_changed();
CREATE TRIGGER visitor_closed AFTER UPDATE ON conversations
    FOR EACH ROW WHEN ((OLD.state = 'closed') <> (NEW.state = 'closed')) EXECUTE FUNCTION visitor_changed();
-- The cascading deletes can no longer find the participants.
CREATE TRIGGER visitor_deleted BEFORE DELETE ON conversations
    FOR EACH ROW EXECUTE FUNCTION visitor_changed();

CREATE OR REPLACE FUNCTION forget_contact_email() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    their_parts   bigint[];
    their_sources bigint[];
    successor     contacts;
BEGIN
    -- After a merge, everything belongs to the other contact, and so do the answers that wait.
    SELECT c.* INTO successor FROM merged_contacts m JOIN contacts c ON c.id = m.into_id WHERE m.id = OLD.id;
    IF FOUND THEN
        -- Without an address of its own, it gets this one. Otherwise nobody has this one any more.
        IF successor.email <> OLD.email THEN
            UPDATE email_messages
            SET from_address = CASE WHEN lower(from_address) = OLD.email THEN successor.email ELSE from_address END,
                to_addresses = ARRAY(SELECT CASE WHEN lower(a) = OLD.email THEN successor.email ELSE a END FROM unnest(to_addresses) WITH ORDINALITY AS t (a, n) ORDER BY n)
            WHERE conversation_id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = successor.id)
                AND (lower(from_address) = OLD.email OR OLD.email = ANY (SELECT lower(a) FROM unnest(to_addresses) AS a));
            UPDATE email_outbox SET to_address = successor.email
            WHERE contact_id IS NULL AND lower(to_address) = OLD.email AND conversation_id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = successor.id);
        END IF;
        UPDATE email_outbox SET contact_id = successor.id, to_address = coalesce(successor.email, to_address)
        WHERE contact_id = OLD.id;
        RETURN OLD;
    END IF;

    SELECT array_agg(id) INTO their_parts FROM conversation_parts WHERE contact_id = OLD.id;
    SELECT array_agg(conversation_id) INTO their_sources FROM conversation_parts WHERE contact_id = OLD.id AND kind = 'source';

    IF their_parts IS NOT NULL THEN
        UPDATE email_messages
        SET from_address = '',
            to_addresses = '{}',
            subject = '',
            quoted_html = NULL,
            dropped_files = '{}'
        WHERE part_id = ANY (their_parts);
    END IF;

    IF their_sources IS NOT NULL THEN
        UPDATE email_messages SET subject = '' WHERE conversation_id = ANY (their_sources);
        UPDATE email_outbox SET subject = '' WHERE conversation_id = ANY (their_sources);
    END IF;

    DELETE FROM email_outbox WHERE contact_id = OLD.id;
    IF OLD.email IS NOT NULL THEN
        UPDATE email_messages
        SET from_address = CASE WHEN lower(from_address) = OLD.email THEN '' ELSE from_address END,
            to_addresses = COALESCE(
                (SELECT array_agg(a) FROM unnest(to_addresses) AS a WHERE lower(a) <> OLD.email),
                '{}'
            )
        WHERE (lower(from_address) = OLD.email OR EXISTS (SELECT 1 FROM unnest(to_addresses) AS a WHERE lower(a) = OLD.email))
            -- Leads can share an address.
            AND NOT EXISTS (SELECT FROM conversation_contacts l JOIN contacts c ON c.id = l.contact_id
                WHERE l.conversation_id = email_messages.conversation_id AND c.id <> OLD.id AND c.email = OLD.email);

        DELETE FROM email_outbox WHERE contact_id IS NULL AND lower(to_address) = OLD.email
            AND NOT EXISTS (SELECT FROM conversation_contacts l JOIN contacts c ON c.id = l.contact_id
                WHERE l.conversation_id = email_outbox.conversation_id AND c.id <> OLD.id AND c.email = OLD.email);
        DELETE FROM ignored_emails WHERE lower(from_address) = OLD.email OR lower(to_address) = OLD.email;
    END IF;
    RETURN OLD;
END $$;
