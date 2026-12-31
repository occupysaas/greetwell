-- Custom attributes, tags and saved segments (C2).
-- Numbered 0015 so 0014 stays free for R1 (#63).

ALTER TABLE contacts ADD COLUMN custom_attributes jsonb NOT NULL DEFAULT '{}';
CREATE INDEX contacts_custom_attributes ON contacts USING gin (custom_attributes jsonb_path_ops);

ALTER TABLE companies ADD COLUMN custom_attributes jsonb NOT NULL DEFAULT '{}';
CREATE INDEX companies_custom_attributes ON companies USING gin (custom_attributes jsonb_path_ops);

ALTER TABLE conversations ADD COLUMN custom_attributes jsonb NOT NULL DEFAULT '{}';
CREATE INDEX conversations_custom_attributes ON conversations USING gin (custom_attributes jsonb_path_ops);

-- Custom attribute definitions per model. Built-in attributes are defined in code.
CREATE TABLE data_attributes (
    id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    model              text NOT NULL CHECK (model IN ('contact', 'company', 'conversation')),
    name               text NOT NULL CHECK (name <> '' AND name ~ '^[a-zA-Z0-9_-]{1,100}$'),
    label              text NOT NULL CHECK (label <> ''),
    description        text NOT NULL DEFAULT '',
    data_type          text NOT NULL CHECK (data_type IN ('string', 'integer', 'float', 'boolean', 'date')),
    options            text[],
    messenger_writable boolean NOT NULL DEFAULT false,
    archived           boolean NOT NULL DEFAULT false,
    created_by         bigint REFERENCES users (number) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (options IS NULL OR data_type = 'string')
);
CREATE UNIQUE INDEX data_attributes_model_name ON data_attributes (model, lower(name));

-- Shared workspace tags.
CREATE TABLE tags (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL CHECK (name <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX tags_name ON tags (lower(name));

CREATE TABLE contact_tags (
    contact_id text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    tag_id     bigint NOT NULL REFERENCES tags ON DELETE CASCADE,
    applied_at timestamptz NOT NULL DEFAULT now(),
    applied_by bigint REFERENCES users (number) ON DELETE SET NULL,
    PRIMARY KEY (contact_id, tag_id)
);
CREATE INDEX contact_tags_tag ON contact_tags (tag_id, contact_id);

CREATE TABLE company_tags (
    company_id text NOT NULL REFERENCES companies ON DELETE CASCADE,
    tag_id     bigint NOT NULL REFERENCES tags ON DELETE CASCADE,
    applied_at timestamptz NOT NULL DEFAULT now(),
    applied_by bigint REFERENCES users (number) ON DELETE SET NULL,
    PRIMARY KEY (company_id, tag_id)
);
CREATE INDEX company_tags_tag ON company_tags (tag_id, company_id);

CREATE TABLE conversation_tags (
    conversation_id bigint NOT NULL REFERENCES conversations ON DELETE CASCADE,
    tag_id          bigint NOT NULL REFERENCES tags ON DELETE CASCADE,
    applied_at      timestamptz NOT NULL DEFAULT now(),
    applied_by      bigint REFERENCES users (number) ON DELETE SET NULL,
    PRIMARY KEY (conversation_id, tag_id)
);
CREATE INDEX conversation_tags_tag ON conversation_tags (tag_id, conversation_id);

-- Saved segments. Predicates are strictly restricted to contact or company fields,
-- custom attributes, and contact/company tags — never conversations — so cached_count
-- never depends on conversations that a reader may not open.
CREATE TABLE segments (
    id           text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{24}$'),
    seq          bigint NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    model        text NOT NULL CHECK (model IN ('contact', 'company')),
    person_type  text NOT NULL CHECK (
        (model = 'contact' AND person_type IN ('contact', 'user')) OR
        (model = 'company' AND person_type = 'company')
    ),
    name         text NOT NULL CHECK (name <> ''),
    query        jsonb NOT NULL,
    cached_count integer NOT NULL DEFAULT 0,
    counted_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX segments_model_name ON segments (model, lower(name));

CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON contact_tags
    FOR EACH ROW EXECUTE FUNCTION live_changed('contact', 'contact_id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON company_tags
    FOR EACH ROW EXECUTE FUNCTION live_changed('company', 'company_id');
CREATE TRIGGER live AFTER INSERT OR UPDATE OR DELETE ON conversation_tags
    FOR EACH ROW EXECUTE FUNCTION live_changed('conversation', 'conversation_id');
