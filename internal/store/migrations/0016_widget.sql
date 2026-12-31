-- Settings for the embeddable website widget (W1). One row. See internal/widget.
CREATE TABLE widget_settings (
    only_one           boolean PRIMARY KEY DEFAULT true CHECK (only_one),
    enabled            boolean NOT NULL DEFAULT true,
    accent_color       text NOT NULL DEFAULT '#1a56db' CHECK (accent_color ~ '^#[0-9a-fA-F]{6}$'),
    background_color   text NOT NULL DEFAULT '#ffffff' CHECK (background_color ~ '^#[0-9a-fA-F]{6}$'),
    position           text NOT NULL DEFAULT 'right' CHECK (position IN ('left', 'right')),
    horizontal_padding integer NOT NULL DEFAULT 20 CHECK (horizontal_padding BETWEEN 0 AND 200),
    vertical_padding   integer NOT NULL DEFAULT 20 CHECK (vertical_padding BETWEEN 0 AND 200),
    title              text NOT NULL DEFAULT 'Support' CHECK (char_length(title) BETWEEN 1 AND 80),
    greeting           text NOT NULL DEFAULT 'Hi! How can we help?' CHECK (char_length(greeting) <= 300),
    default_language   text NOT NULL DEFAULT 'en' CHECK (default_language IN ('en', 'de', 'fr', 'pt-BR', 'he')),
    languages          text[] NOT NULL DEFAULT ARRAY['en', 'de', 'fr', 'pt-BR', 'he']
                       CHECK (cardinality(languages) >= 1 AND default_language = ANY (languages)),
    allowed_origins    text[] NOT NULL DEFAULT ARRAY[]::text[],
    intercom_compat    boolean NOT NULL DEFAULT false,
    changed_at         timestamptz NOT NULL DEFAULT now()
);
INSERT INTO widget_settings DEFAULT VALUES;
