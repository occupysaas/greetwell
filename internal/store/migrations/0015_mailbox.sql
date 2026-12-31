-- Email mailboxes, threaded message records, outbound delivery queue, and
-- administrator-visible log of ignored inbound emails. See internal/mailbox.
CREATE TABLE mailboxes (
    id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name                  text NOT NULL CHECK (name <> ''),
    address               text NOT NULL UNIQUE CHECK (address = lower(address) AND address <> ''),
    reply_domain          text NOT NULL DEFAULT '' CHECK (reply_domain = lower(reply_domain)),
    reply_secret          bytea NOT NULL CHECK (octet_length(reply_secret) >= 32),
    ingest_secret_hash    bytea,
    enabled               boolean NOT NULL DEFAULT true,
    is_default            boolean NOT NULL DEFAULT false,
    handoff_delay_seconds integer NOT NULL DEFAULT 120 CHECK (handoff_delay_seconds >= 0 AND handoff_delay_seconds <= 86400),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX mailboxes_default ON mailboxes (is_default) WHERE is_default;

ALTER TABLE conversations ADD COLUMN mailbox_id bigint REFERENCES mailboxes (id) ON DELETE SET NULL;
CREATE INDEX conversations_mailbox ON conversations (mailbox_id) WHERE mailbox_id IS NOT NULL;

-- Every inbound and outbound email message associated with a conversation part.
CREATE TABLE email_messages (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    mailbox_id      bigint REFERENCES mailboxes (id) ON DELETE SET NULL,
    conversation_id bigint NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    part_id         bigint NOT NULL REFERENCES conversation_parts (id) ON DELETE CASCADE,
    direction       text NOT NULL CHECK (direction IN ('inbound', 'outbound')),
    message_id      text NOT NULL CHECK (message_id <> ''),
    in_reply_to     text NOT NULL DEFAULT '',
    references_ids  text[] NOT NULL DEFAULT '{}',
    from_address    text NOT NULL DEFAULT '',
    to_addresses    text[] NOT NULL DEFAULT '{}',
    subject         text NOT NULL DEFAULT '',
    quoted_html     text,
    dropped_files   text[] NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (mailbox_id, message_id)
);
CREATE INDEX email_messages_conversation ON email_messages (conversation_id, created_at, id);
CREATE INDEX email_messages_message_id ON email_messages (message_id);
CREATE INDEX email_messages_part ON email_messages (part_id);

-- Outbound customer emails waiting for delivery (immediate replies and delayed
-- widget-to-email handoffs). The sender reads bodies only from customer_parts
-- and customer_files so private notes never leave the server.
CREATE TABLE email_outbox (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    mailbox_id      bigint NOT NULL REFERENCES mailboxes (id) ON DELETE CASCADE,
    conversation_id bigint NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    part_id         bigint NOT NULL UNIQUE REFERENCES conversation_parts (id) ON DELETE CASCADE,
    to_address      text NOT NULL CHECK (to_address <> ''),
    subject         text NOT NULL DEFAULT '',
    kind            text NOT NULL CHECK (kind IN ('reply', 'handoff')),
    send_at         timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz,
    cancelled_at    timestamptz,
    attempts        integer NOT NULL DEFAULT 0,
    last_error      text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX email_outbox_due ON email_outbox (send_at, id) WHERE sent_at IS NULL AND cancelled_at IS NULL;
CREATE INDEX email_outbox_conversation ON email_outbox (conversation_id) WHERE sent_at IS NULL AND cancelled_at IS NULL;
CREATE INDEX email_outbox_failed ON email_outbox (conversation_id, part_id)
    WHERE sent_at IS NULL AND cancelled_at IS NOT NULL AND last_error <> '';

CREATE TRIGGER live_email_outbox_failed AFTER UPDATE ON email_outbox
    FOR EACH ROW WHEN (NEW.cancelled_at IS NOT NULL AND NEW.sent_at IS NULL AND NEW.last_error <> '')
    EXECUTE FUNCTION live_changed('conversation', 'conversation_id');

-- Record of inbound emails suppressed by loop, bounce, auto-submitted, parse,
-- or safety filters so administrators can audit why a message did not become a
-- conversation.
CREATE TABLE ignored_emails (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    mailbox_id   bigint REFERENCES mailboxes (id) ON DELETE SET NULL,
    message_id   text NOT NULL DEFAULT '',
    from_address text NOT NULL DEFAULT '',
    to_address   text NOT NULL DEFAULT '',
    subject      text NOT NULL DEFAULT '',
    reason       text NOT NULL CHECK (reason IN (
                     'auto_submitted', 'precedence', 'bounce',
                     'notification_reply', 'self_sender',
                     'blocked_contact', 'empty_body', 'parse_error'
                 )),
    detail       text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ignored_emails_recent ON ignored_emails (created_at DESC, id DESC);
CREATE INDEX ignored_emails_from ON ignored_emails (lower(from_address)) WHERE from_address <> '';
CREATE INDEX ignored_emails_to ON ignored_emails (lower(to_address)) WHERE to_address <> '';

-- Deleting a contact removes all of their email data even in conversations
-- shared with other contacts (runs after forget_conversations alphabetically).
CREATE FUNCTION forget_contact_email() RETURNS trigger LANGUAGE plpgsql AS $$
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
            WHERE lower(to_address) = OLD.email AND conversation_id IN (SELECT conversation_id FROM conversation_contacts WHERE contact_id = successor.id);
        END IF;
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

        DELETE FROM email_outbox WHERE lower(to_address) = OLD.email
            AND NOT EXISTS (SELECT FROM conversation_contacts l JOIN contacts c ON c.id = l.contact_id
                WHERE l.conversation_id = email_outbox.conversation_id AND c.id <> OLD.id AND c.email = OLD.email);
        DELETE FROM ignored_emails WHERE lower(from_address) = OLD.email OR lower(to_address) = OLD.email;
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER forget_email_data BEFORE DELETE ON contacts FOR EACH ROW EXECUTE FUNCTION forget_contact_email();
