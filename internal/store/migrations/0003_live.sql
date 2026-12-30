-- Tells every server what changed, once the transaction is committed. The arguments
-- are pairs: a kind, and the column with its id. See internal/live.
CREATE FUNCTION live_changed() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    changed jsonb;
BEGIN
    IF TG_OP = 'DELETE' THEN
        changed := to_jsonb(OLD);
    ELSE
        changed := to_jsonb(NEW);
    END IF;
    FOR i IN 0 .. TG_NARGS - 1 BY 2 LOOP
        PERFORM pg_notify('greetwell', TG_ARGV[i] || ':' || (changed ->> TG_ARGV[i + 1]));
    END LOOP;
    RETURN NULL;
END $$;

CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON contacts
    FOR EACH ROW EXECUTE FUNCTION live_changed('contact', 'id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON companies
    FOR EACH ROW EXECUTE FUNCTION live_changed('company', 'id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON contact_companies
    FOR EACH ROW EXECUTE FUNCTION live_changed('contact', 'contact_id', 'company', 'company_id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON contact_notes
    FOR EACH ROW EXECUTE FUNCTION live_changed('contact', 'contact_id');

-- Who has what open. The page makes up the id, and renews the row. Losing this in a
-- crash doesn't matter.
CREATE UNLOGGED TABLE presence (
    account    bigint NOT NULL REFERENCES users (number) ON DELETE CASCADE,
    id         text NOT NULL,
    kind       text NOT NULL,
    subject    text NOT NULL,
    doing      text NOT NULL CHECK (doing IN ('reading', 'writing')),
    seen_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account, id)
);
CREATE INDEX presence_subject ON presence (kind, subject);
