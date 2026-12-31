-- For reports, which count by date.
CREATE INDEX conversations_created ON conversations (created_at);
CREATE INDEX conversation_parts_created ON conversation_parts (created_at);
CREATE INDEX conversation_parts_closed ON conversation_parts (created_at) WHERE kind = 'close';
CREATE INDEX response_clocks_started ON response_clocks (started_at);
-- What came before a part, without reading the texts.
CREATE INDEX conversation_parts_order ON conversation_parts (conversation_id, id) INCLUDE (state, kind, public, author_type, created_at);
