-- For searching inside names and addresses. It comes with PostgreSQL.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- The compatible API names teammates by number.
ALTER TABLE users ADD COLUMN number bigint GENERATED ALWAYS AS IDENTITY UNIQUE;

-- The people who write to us (leads) and those that the customer's own product
-- knows (users). Ids are 24 hexadecimal digits, so that an import can keep them.
-- seq is the order in lists. Addresses are kept in lower case. Text is never empty:
-- it is null instead.
CREATE TABLE contacts (
    id                       text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{24}$'),
    seq                      bigint NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    role                     text NOT NULL CHECK (role IN ('lead', 'user')),
    external_id              text UNIQUE CHECK (external_id <> ''),
    email                    text CHECK (email <> '' AND email COLLATE "C" = lower(email)),
    phone                    text CHECK (phone <> ''),
    name                     text CHECK (name <> ''),
    avatar_url               text CHECK (avatar_url <> ''),
    owner                    bigint REFERENCES users (number) ON DELETE SET NULL,
    unsubscribed_from_emails boolean NOT NULL DEFAULT false,
    marked_email_as_spam     boolean NOT NULL DEFAULT false,
    has_hard_bounced         boolean NOT NULL DEFAULT false,
    signed_up_at             timestamptz,
    last_seen_at             timestamptz,
    archived                 boolean NOT NULL DEFAULT false,
    blocked                  boolean NOT NULL DEFAULT false,
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contacts_email ON contacts (email);
CREATE INDEX contacts_external_id_lower ON contacts (lower(external_id));
CREATE INDEX contacts_owner ON contacts (owner);
CREATE INDEX contacts_text ON contacts USING gin (name gin_trgm_ops, email gin_trgm_ops, phone gin_trgm_ops);

-- company_id is the customer's own name for the company.
CREATE TABLE companies (
    id                text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{24}$'),
    seq               bigint NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    company_id        text NOT NULL UNIQUE CHECK (company_id <> ''),
    name              text CHECK (name <> ''),
    plan              text CHECK (plan <> ''),
    size              bigint,
    website           text CHECK (website <> ''),
    industry          text CHECK (industry <> ''),
    monthly_spend     bigint,
    remote_created_at timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX companies_text ON companies USING gin (name gin_trgm_ops, company_id gin_trgm_ops);

CREATE TABLE contact_companies (
    contact_id text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    company_id text NOT NULL REFERENCES companies ON DELETE CASCADE,
    PRIMARY KEY (contact_id, company_id)
);
CREATE INDEX contact_companies_company ON contact_companies (company_id);

-- What teammates write about a contact, as plain text. Nobody else ever sees it.
CREATE TABLE contact_notes (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    contact_id text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    author     bigint REFERENCES users (number) ON DELETE SET NULL,
    body       text NOT NULL CHECK (body <> ''),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX contact_notes_contact ON contact_notes (contact_id, id);

-- Where a merged lead went.
CREATE TABLE merged_contacts (
    id        text PRIMARY KEY,
    into_id   text NOT NULL REFERENCES contacts ON DELETE CASCADE,
    merged_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX merged_contacts_into ON merged_contacts (into_id);
