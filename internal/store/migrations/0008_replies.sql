-- Texts that teammates use again. One without an owner is shared: everyone who answers has
-- it. Fields are written as {{user.name|fallback:"there"}}, see internal/replies.
CREATE TABLE saved_replies (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner      bigint REFERENCES users (number) ON DELETE CASCADE,
    name       text NOT NULL CHECK (name <> ''),
    body       text NOT NULL CHECK (body <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX saved_replies_name ON saved_replies (coalesce(owner, 0), lower(name));

-- Colleagues who are named in a note. It is for teammates only, as the note is.
CREATE TABLE mentions (
    part_id         bigint NOT NULL REFERENCES conversation_parts ON DELETE CASCADE,
    conversation_id bigint NOT NULL REFERENCES conversations ON DELETE CASCADE,
    person          bigint NOT NULL REFERENCES users (number) ON DELETE CASCADE,
    name            text NOT NULL, -- as it was then
    seen_at         timestamptz,
    PRIMARY KEY (part_id, person)
);
CREATE INDEX mentions_person ON mentions (person, conversation_id);
CREATE INDEX mentions_conversation ON mentions (conversation_id);
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON mentions
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation', 'conversation_id');
