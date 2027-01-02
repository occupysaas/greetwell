CREATE TABLE mailbox_checks (
    mailbox_id bigint PRIMARY KEY REFERENCES mailboxes (id) ON DELETE CASCADE,
    code_hash  bytea NOT NULL,
    started_at timestamptz NOT NULL,
    arrived_at timestamptz,
    not_sent   text,
    send_error text,
    signature  jsonb,
    records    jsonb
);

CREATE FUNCTION forget_mailbox_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM mailbox_checks WHERE mailbox_id = OLD.id;
    RETURN NEW;
END;
$$;

CREATE TRIGGER forget_mailbox_check
AFTER UPDATE OF address, reply_domain ON mailboxes
FOR EACH ROW WHEN (OLD.address <> NEW.address OR OLD.reply_domain <> NEW.reply_domain)
EXECUTE FUNCTION forget_mailbox_check();
