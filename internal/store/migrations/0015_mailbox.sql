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
    mailbox_id      bigint NOT NULL REFERENCES mailboxes (id) ON DELETE CASCADE,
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
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (mailbox_id, message_id)
);
CREATE INDEX email_messages_conversation ON email_messages (conversation_id, created_at, id);
CREATE INDEX email_messages_message_id ON email_messages (message_id);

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

-- Record of inbound emails suppressed by loop, bounce, auto-submitted, or
-- safety filters so administrators can audit why a message did not become a
-- conversation.
CREATE TABLE ignored_emails (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    mailbox_id   bigint REFERENCES mailboxes (id) ON DELETE SET NULL,
    message_id   text NOT NULL DEFAULT '',
    from_address text NOT NULL DEFAULT '',
    to_address   text NOT NULL DEFAULT '',
    subject      text NOT NULL DEFAULT '',
    reason       text NOT NULL CHECK (reason IN (
                     'auto_submitted', 'precedence', 'auto_response_suppress',
                     'bounce', 'notification_reply', 'self_sender',
                     'blocked_contact', 'empty_body'
                 )),
    detail       text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ignored_emails_recent ON ignored_emails (created_at DESC, id DESC);
CREATE INDEX ignored_emails_from ON ignored_emails (lower(from_address)) WHERE from_address <> '';
CREATE INDEX ignored_emails_to ON ignored_emails (lower(to_address)) WHERE to_address <> '';

-- Deleting a contact also removes any ignored email rows carrying their address.
CREATE FUNCTION forget_ignored_emails() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.email IS NOT NULL THEN
        DELETE FROM ignored_emails WHERE lower(from_address) = OLD.email OR lower(to_address) = OLD.email;
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER forget_ignored_emails BEFORE DELETE ON contacts FOR EACH ROW EXECUTE FUNCTION forget_ignored_emails();
