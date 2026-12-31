-- For reports, which count by date.
CREATE INDEX conversations_created ON conversations (created_at);
CREATE INDEX conversation_parts_created ON conversation_parts (created_at);
CREATE INDEX conversation_parts_closed ON conversation_parts (created_at) WHERE kind = 'close';
CREATE INDEX response_clocks_started ON response_clocks (started_at);
