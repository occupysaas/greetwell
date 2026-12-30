CREATE EXTENSION IF NOT EXISTS unaccent;

-- The words of a text, each once, without capitals and accents. Everything that searches uses
-- this, so both sides are cut the same way. It names its rules for letters, because
-- those of the database can be anything.
CREATE FUNCTION words_of(content text) RETURNS text[] LANGUAGE sql STABLE AS $$
    SELECT coalesce(array_agg(DISTINCT left(w, 100)), '{}')
    FROM regexp_split_to_table(lower(unaccent(normalize(
        -- accents, and the vowel signs of Hebrew and Arabic
        regexp_replace(normalize(content, NFKD), '[\u0300-\u036f\u0591-\u05bd\u05bf\u05c1\u05c2\u05c4\u05c5\u05c7\u064b-\u065f]', '', 'g'), NFKC)) COLLATE pg_c_utf8),
        '[^[:alnum:]]+') w
    WHERE w <> ''
$$;

-- What a search finds: one list of words for each conversation. Triggers keep it. See internal/search.
CREATE TABLE conversation_words (
    conversation_id bigint PRIMARY KEY REFERENCES conversations ON DELETE CASCADE,
    words           tsvector NOT NULL
);
CREATE INDEX conversation_words_words ON conversation_words USING gin (words);

-- PostgreSQL refuses a list over 1 MB, and then the message couldn't be saved. So it stops growing.
CREATE FUNCTION most_words() RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT 1000000';

-- Text was added to a conversation.
CREATE FUNCTION add_words(id bigint, content text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    known tsvector;
    more  text[];
BEGIN
    more := words_of(content);
    SELECT words INTO known FROM conversation_words WHERE conversation_id = id FOR UPDATE;
    IF NOT FOUND OR more IS NULL OR more = '{}' THEN
        RETURN;
    END IF;
    SELECT array_agg(w) INTO more FROM (
        SELECT w, sum(octet_length(w) + 4) OVER (ORDER BY w) AS size
        FROM (SELECT unnest(more) AS w EXCEPT SELECT lexeme FROM unnest(known)) n) s
    WHERE size <= most_words() - (SELECT coalesce(sum(octet_length(lexeme) + 4), 0) FROM unnest(known));
    IF more IS NOT NULL THEN
        UPDATE conversation_words SET words = words || array_to_tsvector(more) WHERE conversation_id = id;
    END IF;
END $$;

-- Text went away or changed, so the list is made again. The lock comes first: the next command
-- then sees what others wrote while this one waited.
CREATE FUNCTION rebuild_words(id bigint) RETURNS void LANGUAGE plpgsql AS $$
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
                UNION ALL SELECT p.id, p.body_text FROM conversation_parts p WHERE p.conversation_id = rebuild_words.id
                UNION ALL SELECT p.id, f.name FROM conversation_parts p JOIN conversation_files f ON f.part_id = p.id WHERE p.conversation_id = rebuild_words.id
            ) texts, unnest(words_of(content)) w GROUP BY w) n) s
    WHERE size <= most_words();
    UPDATE conversation_words SET words = array_to_tsvector(coalesce(list, '{}')) WHERE conversation_id = id;
END $$;

CREATE FUNCTION conversation_words_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO conversation_words VALUES (NEW.id, array_to_tsvector(words_of(concat_ws(' ', NEW.title, NEW.subject))));
    ELSE
        PERFORM rebuild_words(NEW.id);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER words_new AFTER INSERT ON conversations FOR EACH ROW EXECUTE FUNCTION conversation_words_changed();
CREATE TRIGGER words_changed AFTER UPDATE OF title, subject ON conversations FOR EACH ROW
    WHEN ((OLD.title, OLD.subject) IS DISTINCT FROM (NEW.title, NEW.subject)) EXECUTE FUNCTION conversation_words_changed();

CREATE FUNCTION part_words_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM add_words(NEW.conversation_id, NEW.body_text);
    ELSE
        PERFORM rebuild_words(OLD.conversation_id);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER words_new AFTER INSERT ON conversation_parts FOR EACH ROW WHEN (NEW.body_text <> '') EXECUTE FUNCTION part_words_changed();
CREATE TRIGGER words_changed AFTER UPDATE OF body_text ON conversation_parts FOR EACH ROW
    WHEN (OLD.body_text IS DISTINCT FROM NEW.body_text) EXECUTE FUNCTION part_words_changed();
CREATE TRIGGER words_gone AFTER DELETE ON conversation_parts FOR EACH ROW EXECUTE FUNCTION part_words_changed();

CREATE FUNCTION file_words_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM add_words(p.conversation_id, NEW.name) FROM conversation_parts p WHERE p.id = NEW.part_id;
    ELSE
        PERFORM rebuild_words(p.conversation_id) FROM conversation_parts p WHERE p.id = OLD.part_id;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER words AFTER INSERT OR DELETE OR UPDATE OF name ON conversation_files FOR EACH ROW EXECUTE FUNCTION file_words_changed();

CREATE FUNCTION participant_words_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM add_words(NEW.conversation_id, concat_ws(' ', k.name, k.email)) FROM contacts k WHERE k.id = NEW.contact_id;
    ELSE
        PERFORM rebuild_words(OLD.conversation_id);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER words AFTER INSERT OR DELETE OR UPDATE OF contact_id ON conversation_contacts FOR EACH ROW EXECUTE FUNCTION participant_words_changed();

CREATE FUNCTION contact_words_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM rebuild_words(l.conversation_id) FROM (SELECT conversation_id FROM conversation_contacts WHERE contact_id = NEW.id ORDER BY conversation_id) l;
    RETURN NULL;
END $$;
CREATE TRIGGER words AFTER UPDATE OF name, email ON contacts FOR EACH ROW
    WHEN ((OLD.name, OLD.email) IS DISTINCT FROM (NEW.name, NEW.email)) EXECUTE FUNCTION contact_words_changed();

INSERT INTO conversation_words SELECT id, '' FROM conversations;
SELECT rebuild_words(conversation_id) FROM conversation_words;
