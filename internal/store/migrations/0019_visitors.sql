-- Visitor identity (W2).

CREATE TABLE widget_secrets (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    secret     bytea NOT NULL CHECK (octet_length(secret) >= 32),
    created_by bigint REFERENCES users (number) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    used_at    timestamptz
);

CREATE TABLE visitor_sessions (
    hash       bytea PRIMARY KEY,
    contact_id text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    used_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX visitor_sessions_contact ON visitor_sessions (contact_id);
CREATE INDEX visitor_sessions_used ON visitor_sessions (used_at);

ALTER TABLE conversations ADD COLUMN from_widget boolean NOT NULL DEFAULT false;
