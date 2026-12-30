-- When the last message or note was written. Other changes don't move a conversation.
ALTER TABLE conversations ADD COLUMN active_at timestamptz;
UPDATE conversations c SET active_at = coalesce((SELECT max(p.created_at) FROM conversation_parts p WHERE p.conversation_id = c.id
    AND (p.kind IN ('source', 'comment', 'note', 'quick_reply') OR p.body IS NOT NULL)), c.created_at);
ALTER TABLE conversations ALTER COLUMN active_at SET NOT NULL, ALTER COLUMN active_at SET DEFAULT now();
CREATE INDEX conversations_active ON conversations (state, active_at, id);
CREATE INDEX conversations_waiting ON conversations (state, coalesce(waiting_since, 'infinity'), id);

-- What someone saved for themselves. assignee and team are a word such as me, or an id.
CREATE TABLE inbox_views (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner    bigint NOT NULL REFERENCES users (number) ON DELETE CASCADE,
    name     text NOT NULL CHECK (name <> ''),
    state    text NOT NULL,
    assignee text NOT NULL,
    team     text NOT NULL,
    sort     text NOT NULL
);
CREATE UNIQUE INDEX inbox_views_name ON inbox_views (owner, lower(name));
