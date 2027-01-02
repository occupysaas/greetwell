CREATE TABLE ticket_states (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    category text NOT NULL CHECK (category IN ('submitted','in_progress','waiting_on_customer','resolved')),
    name text,
    customer_name text,
    position integer NOT NULL,
    archived boolean NOT NULL DEFAULT false
);
INSERT INTO ticket_states(category,position) VALUES
    ('submitted',1), ('in_progress',2), ('waiting_on_customer',3), ('resolved',4);

CREATE TABLE ticket_types (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    icon text NOT NULL DEFAULT '🎟️',
    category text NOT NULL CHECK (category IN ('Customer','Back-office','Tracker')),
    is_internal boolean NOT NULL DEFAULT false CHECK (is_internal = (category <> 'Customer')),
    archived boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ticket_types_name ON ticket_types(lower(name)) WHERE NOT archived;
CREATE TABLE ticket_type_states (
    type bigint NOT NULL REFERENCES ticket_types,
    state bigint NOT NULL REFERENCES ticket_states,
    position integer NOT NULL,
    PRIMARY KEY (type,state)
);
CREATE TABLE ticket_fields (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    type bigint NOT NULL REFERENCES ticket_types,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    kind text NOT NULL CHECK (kind IN ('string','list','integer','decimal','boolean','datetime')),
    multiline boolean NOT NULL DEFAULT false,
    items jsonb NOT NULL DEFAULT '[]',
    required boolean NOT NULL DEFAULT false,
    required_for_contacts boolean NOT NULL DEFAULT false,
    visible_on_create boolean NOT NULL DEFAULT true,
    visible_to_contacts boolean NOT NULL DEFAULT true,
    built_in boolean NOT NULL DEFAULT false,
    position integer NOT NULL,
    archived boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (type,name) DEFERRABLE INITIALLY DEFERRED
);

-- Avoid scanning existing history under migration locks. The previous checks
-- were stricter, existing conversations get internal=false and all new foreign
-- keys start NULL. NOT VALID still checks new and changed rows.
ALTER TABLE conversations ADD COLUMN internal boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT internal_without_widget_or_mailbox CHECK (NOT internal OR (NOT from_widget AND mailbox_id IS NULL)) NOT VALID;
CREATE TABLE tickets (
    conversation_id bigint PRIMARY KEY REFERENCES conversations ON DELETE CASCADE,
    number bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    type bigint NOT NULL REFERENCES ticket_types,
    state bigint NOT NULL REFERENCES ticket_states,
    fields jsonb NOT NULL DEFAULT '{}',
    channel text NOT NULL DEFAULT '' CHECK (channel IN ('','email','messenger')),
    company_id text REFERENCES companies ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tickets_type ON tickets(type);
CREATE INDEX tickets_state ON tickets(state);
CREATE INDEX tickets_company ON tickets(company_id);
CREATE TABLE ticket_links (
    ticket bigint REFERENCES tickets ON DELETE CASCADE,
    conversation bigint REFERENCES conversations ON DELETE CASCADE,
    PRIMARY KEY (ticket,conversation)
);
CREATE INDEX ticket_links_conversation ON ticket_links(conversation);
ALTER TABLE inbox_views ADD COLUMN ticket text NOT NULL DEFAULT '',
    ADD COLUMN ticket_type bigint, ADD COLUMN ticket_state bigint,
    ADD FOREIGN KEY (ticket_type) REFERENCES ticket_types NOT VALID,
    ADD FOREIGN KEY (ticket_state) REFERENCES ticket_states NOT VALID;

ALTER TABLE conversation_parts DROP CONSTRAINT conversation_parts_kind_check,
    DROP CONSTRAINT conversation_parts_check,
    ADD CHECK (kind IN ('source','comment','note','quick_reply','open','close','snoozed','assignment',
        'assign_and_reopen','participant_added','participant_removed','ticket_state','ticket_field')) NOT VALID,
    ADD CONSTRAINT only_customer_kinds_public CHECK (NOT public OR kind IN ('source','comment','quick_reply','open','close','ticket_state')) NOT VALID,
    ADD COLUMN may_email boolean NOT NULL DEFAULT true,
    ADD COLUMN ticket_state bigint, ADD FOREIGN KEY (ticket_state) REFERENCES ticket_states NOT VALID,
    ADD COLUMN ticket_state_before bigint, ADD FOREIGN KEY (ticket_state_before) REFERENCES ticket_states NOT VALID,
    ADD COLUMN ticket_field bigint, ADD FOREIGN KEY (ticket_field) REFERENCES ticket_fields NOT VALID,
    ADD COLUMN ticket_value jsonb, ADD COLUMN ticket_value_before jsonb;
ALTER TABLE email_outbox DROP CONSTRAINT email_outbox_kind_check,
    ADD CHECK (kind IN ('reply','handoff','state')) NOT VALID,
    ADD COLUMN state_part bigint,
    ADD FOREIGN KEY (state_part) REFERENCES conversation_parts ON DELETE SET NULL NOT VALID;
CREATE INDEX email_outbox_state_part ON email_outbox(state_part) WHERE state_part IS NOT NULL;

CREATE FUNCTION keep_internal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.internal <> OLD.internal THEN
        RAISE EXCEPTION 'A conversation cannot change whether it is internal';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER keep_internal BEFORE UPDATE OF internal ON conversations FOR EACH ROW EXECUTE FUNCTION keep_internal();

-- Check the final rows. A merge can briefly leave both contacts on a ticket.
CREATE FUNCTION check_internal(chat bigint) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    private boolean;
    expected boolean;
BEGIN
    -- Compatible with the key share locks of two concurrent contact inserts.
    SELECT internal INTO private FROM conversations WHERE id = chat FOR NO KEY UPDATE;
    IF NOT FOUND THEN RETURN; END IF;
    SELECT k.is_internal INTO expected FROM tickets t JOIN ticket_types k ON k.id=t.type
        WHERE t.conversation_id=chat FOR SHARE OF k;
    IF private <> coalesce(expected,false) THEN
        RAISE EXCEPTION 'Only a ticket of an internal type can be internal and it must be internal';
    END IF;
    IF private THEN
        IF EXISTS (SELECT FROM conversation_contacts WHERE conversation_id=chat OFFSET 1) THEN
            RAISE EXCEPTION 'An internal ticket has at most one contact';
        END IF;
        IF EXISTS (SELECT FROM conversation_parts WHERE conversation_id=chat
            AND (public OR contact_id IS NOT NULL OR author_type IN ('user','lead'))) THEN
            RAISE EXCEPTION 'An internal ticket cannot have public parts or parts by a contact';
        END IF;
        IF EXISTS (SELECT FROM email_outbox WHERE conversation_id=chat) THEN
            RAISE EXCEPTION 'An internal ticket cannot send email';
        END IF;
        IF EXISTS (SELECT FROM ticket_links WHERE conversation=chat) THEN
            RAISE EXCEPTION 'A link cannot point to an internal conversation';
        END IF;
        IF EXISTS (SELECT FROM tickets WHERE conversation_id=chat AND channel<>'') THEN
            RAISE EXCEPTION 'An internal ticket cannot have a channel';
        END IF;
    ELSIF EXISTS (SELECT FROM ticket_links WHERE ticket=chat) THEN
        RAISE EXCEPTION 'Only internal tickets can have links';
    END IF;
END $$;

CREATE FUNCTION guard_ticket() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    chat bigint;
BEGIN
    IF TG_TABLE_NAME='ticket_types' THEN
        FOR chat IN SELECT conversation_id FROM tickets WHERE type=OLD.id ORDER BY conversation_id LOOP
            PERFORM check_internal(chat);
        END LOOP;
    ELSIF TG_TABLE_NAME='conversations' THEN
        PERFORM check_internal(NEW.id);
    ELSIF TG_TABLE_NAME IN ('conversation_contacts','conversation_parts','email_outbox') THEN
        -- Internal never changes. Removing a child cannot break these guards.
        IF EXISTS (SELECT FROM conversations WHERE id=NEW.conversation_id AND internal) THEN
            PERFORM check_internal(NEW.conversation_id);
        END IF;
    ELSIF TG_TABLE_NAME='ticket_links' THEN
        PERFORM check_internal(least(NEW.ticket, NEW.conversation));
        PERFORM check_internal(greatest(NEW.ticket, NEW.conversation));
    ELSE
        FOR chat IN SELECT DISTINCT unnest(ARRAY[OLD.conversation_id,NEW.conversation_id]) ORDER BY 1 LOOP
            IF chat IS NOT NULL THEN PERFORM check_internal(chat); END IF;
        END LOOP;
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER guard AFTER INSERT ON conversations DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.internal) EXECUTE FUNCTION guard_ticket();
CREATE CONSTRAINT TRIGGER guard AFTER UPDATE ON ticket_types DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (OLD.is_internal <> NEW.is_internal) EXECUTE FUNCTION guard_ticket();
CREATE CONSTRAINT TRIGGER guard AFTER INSERT OR UPDATE OF conversation_id,type,channel OR DELETE ON tickets DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION guard_ticket();
CREATE CONSTRAINT TRIGGER guard AFTER INSERT OR UPDATE ON ticket_links DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION guard_ticket();
CREATE CONSTRAINT TRIGGER guard AFTER INSERT OR UPDATE OF conversation_id,contact_id ON conversation_contacts
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION guard_ticket();
CREATE CONSTRAINT TRIGGER guard AFTER INSERT OR UPDATE OF conversation_id,public,author_type,contact_id ON conversation_parts
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION guard_ticket();
CREATE CONSTRAINT TRIGGER guard AFTER INSERT OR UPDATE OF conversation_id ON email_outbox
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION guard_ticket();

CREATE OR REPLACE VIEW customer_parts AS
    SELECT p.id,p.conversation_id,p.kind,p.author_type,p.contact_id,
        CASE WHEN p.kind <> 'ticket_state' THEN u.name END AS admin_name,
        CASE WHEN p.kind <> 'ticket_state' THEN p.body END AS body,
        CASE WHEN p.kind <> 'ticket_state' THEN p.body_text END AS body_text,
        CASE WHEN p.kind <> 'ticket_state' THEN p.options END AS options,
        CASE WHEN p.kind <> 'ticket_state' THEN p.choice END AS choice,
        p.redacted,p.created_at,p.by_email,
        s.category AS state_category,s.customer_name
    FROM conversation_parts p LEFT JOIN users u ON u.number=p.admin
    LEFT JOIN ticket_states s ON p.kind='ticket_state' AND s.id=p.ticket_state
    JOIN conversations c ON c.id=p.conversation_id
    WHERE NOT c.internal AND p.public AND p.kind IN ('source','comment','quick_reply','open','close','ticket_state');
CREATE OR REPLACE VIEW customer_files AS
    SELECT f.* FROM conversation_files f JOIN customer_parts p ON p.id=f.part_id WHERE p.kind <> 'ticket_state';
CREATE OR REPLACE VIEW visitor_parts AS
    SELECT id,conversation_id,kind,author_type,contact_id,admin_name,
        CASE WHEN NOT by_email THEN body END AS body,
        CASE WHEN NOT by_email THEN body_text END AS body_text,
        CASE WHEN NOT by_email THEN options END AS options,
        CASE WHEN NOT by_email THEN choice END AS choice,
        redacted,created_at,by_email,state_category,customer_name
    FROM customer_parts;
CREATE VIEW emailable_parts AS
    SELECT c.* FROM customer_parts c JOIN conversation_parts p ON p.id=c.id WHERE p.may_email;

CREATE OR REPLACE FUNCTION goes_by_email(conversation bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT by_email FROM customer_parts
        WHERE conversation_id=conversation AND author_type IN ('lead','user') ORDER BY id DESC LIMIT 1),
        (SELECT channel='email' FROM tickets WHERE conversation_id=conversation),false)
$$;

CREATE OR REPLACE FUNCTION answered_contact(part bigint) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT cc.contact_id FROM conversation_parts a
    JOIN conversation_contacts cc ON cc.conversation_id=a.conversation_id
    LEFT JOIN tickets t ON t.conversation_id=a.conversation_id
    LEFT JOIN LATERAL (SELECT p.id,p.contact_id FROM customer_parts p WHERE p.conversation_id=a.conversation_id
        AND p.id<a.id AND p.author_type IN ('lead','user') ORDER BY p.id DESC LIMIT 1) writer ON true
    WHERE a.id=part AND (cc.contact_id=writer.contact_id OR (writer.id IS NULL AND t.channel<>''))
    ORDER BY cc.added_at,cc.contact_id LIMIT 1
$$;

CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON tickets
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation','conversation_id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON ticket_links
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation','ticket','conversation','conversation');
CREATE TRIGGER visitor_ticket AFTER INSERT ON tickets
    FOR EACH ROW EXECUTE FUNCTION visitor_changed();
CREATE TRIGGER visitor_ticket_state AFTER UPDATE OF state ON tickets
    FOR EACH ROW WHEN (OLD.state <> NEW.state) EXECUTE FUNCTION visitor_changed();

CREATE OR REPLACE FUNCTION forget_conversations() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    theirs bigint[];
BEGIN
    -- Two of its contacts could go at the same moment.
    PERFORM FROM conversations WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = OLD.id
        UNION SELECT conversation_id FROM conversation_parts WHERE contact_id = OLD.id) ORDER BY id FOR UPDATE;
    DELETE FROM conversations c WHERE id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = OLD.id)
        AND (NOT c.internal OR EXISTS (
            SELECT FROM tickets t JOIN ticket_types k ON k.id=t.type
            WHERE t.conversation_id=c.id AND k.category='Back-office'
              AND NOT EXISTS (SELECT FROM ticket_links l JOIN conversation_contacts cc ON cc.conversation_id=l.conversation
                  WHERE l.ticket=c.id AND cc.contact_id<>OLD.id)))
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

CREATE OR REPLACE FUNCTION rebuild_words(id bigint) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    list text[];
BEGIN
    PERFORM FROM conversation_words WHERE conversation_id = id FOR UPDATE;
    IF NOT FOUND OR NOT EXISTS (SELECT FROM conversations c WHERE c.id = rebuild_words.id) THEN
        RETURN; -- it is being deleted
    END IF;
    SELECT array_agg(w) INTO list FROM (
        SELECT w, sum(octet_length(w) + 4) OVER (ORDER BY first, w) AS size FROM (
            SELECT w, min(place) AS first FROM (
                SELECT 0 AS place, concat_ws(' ', c.title, c.subject) AS content FROM conversations c WHERE c.id = rebuild_words.id
                UNION ALL SELECT 0, concat_ws(' ', k.name, k.email) FROM conversation_contacts l JOIN contacts k ON k.id = l.contact_id WHERE l.conversation_id = rebuild_words.id
                UNION ALL SELECT 0, t.number::text FROM tickets t WHERE t.conversation_id=rebuild_words.id
                UNION ALL SELECT 0, v.value FROM tickets t
                    CROSS JOIN LATERAL jsonb_each_text(t.fields) v
                    JOIN ticket_fields f ON f.type=t.type AND f.id::text=v.key AND f.kind='string'
                    WHERE t.conversation_id=rebuild_words.id
                UNION ALL SELECT p.id, p.body_text FROM conversation_parts p WHERE p.conversation_id = rebuild_words.id
                UNION ALL SELECT p.id, f.name FROM conversation_parts p JOIN conversation_files f ON f.part_id = p.id WHERE p.conversation_id = rebuild_words.id
            ) texts, unnest(words_of(content)) w GROUP BY w) n) s
    WHERE size <= most_words();
    UPDATE conversation_words SET words = array_to_tsvector(coalesce(list, '{}')) WHERE conversation_id = id;
END $$;

CREATE FUNCTION ticket_words_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM rebuild_words(coalesce(NEW.conversation_id,OLD.conversation_id));
    RETURN NULL;
END $$;
CREATE TRIGGER words AFTER INSERT OR UPDATE OF fields OR DELETE ON tickets
    FOR EACH ROW EXECUTE FUNCTION ticket_words_changed();

-- Only changes to labels seen in a chat should wake its visitors.
CREATE FUNCTION ticket_label_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    chat bigint;
BEGIN
    FOR chat IN SELECT conversation_id FROM tickets
        WHERE CASE WHEN TG_TABLE_NAME='ticket_types' THEN type=NEW.id ELSE state=NEW.id END LOOP
        PERFORM pg_notify('greetwell','conversation:' || chat);
        IF (TG_TABLE_NAME='ticket_types' OR to_jsonb(OLD)->'customer_name' IS DISTINCT FROM to_jsonb(NEW)->'customer_name')
            AND EXISTS (SELECT FROM conversations WHERE id=chat AND from_widget AND NOT internal) THEN
            PERFORM pg_notify('greetwell','visitor:' || contact_id) FROM conversation_contacts WHERE conversation_id=chat;
        END IF;
    END LOOP;
    RETURN NULL;
END $$;
CREATE TRIGGER live AFTER UPDATE OF name ON ticket_types FOR EACH ROW
    WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION ticket_label_changed();
CREATE TRIGGER live AFTER UPDATE OF name,customer_name ON ticket_states FOR EACH ROW
    EXECUTE FUNCTION ticket_label_changed();
