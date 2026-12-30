-- Office hours and targets. The row without a team is the standard. See internal/sla.
CREATE TABLE response_times (
    team        bigint UNIQUE NULLS NOT DISTINCT REFERENCES teams ON DELETE CASCADE,
    zone        text NOT NULL,
    hours       jsonb NOT NULL,    -- day (0 is Sunday), from and to in minutes. Empty for every hour
    holidays    jsonb NOT NULL,    -- date, name and annual
    first_reply integer CHECK (first_reply > 0), -- in minutes of office time
    next_reply  integer CHECK (next_reply > 0),
    closing     integer CHECK (closing > 0)
);

-- One for each promise about a conversation. It has a copy of the hours and the target,
-- so that new settings don't change it. Reports can count from here.
CREATE TABLE response_clocks (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id bigint NOT NULL REFERENCES conversations ON DELETE CASCADE,
    kind            text NOT NULL CHECK (kind IN ('first_reply', 'next_reply', 'closing')),
    source          text NOT NULL,        -- standard, the id of a team, or empty if nothing was set
    name            text NOT NULL,
    schedule        jsonb NOT NULL,
    target_ms       bigint,               -- NULL if there was none. Such a clock is never shown
    started_at      timestamptz NOT NULL,
    used_ms         bigint NOT NULL,      -- office time until since
    since           timestamptz,          -- NULL while it is paused, and at the end
    warns_at        timestamptz,
    ends_at         timestamptz,
    warned          boolean NOT NULL,
    missed_at       timestamptz,
    ended_at        timestamptz,
    result          text CHECK (result IN ('met', 'missed', 'cancelled')),
    round_ended_at  timestamptz,          -- when the conversation was closed after this
    CHECK ((ended_at IS NULL) = (result IS NULL))
);
CREATE INDEX response_clocks_conversation ON response_clocks (conversation_id, round_ended_at);
CREATE UNIQUE INDEX response_clocks_one ON response_clocks (conversation_id, (kind = 'closing')) WHERE ended_at IS NULL;
CREATE INDEX response_clocks_warns ON response_clocks (warns_at) WHERE ended_at IS NULL AND NOT warned;
CREATE INDEX response_clocks_ends ON response_clocks (ends_at) WHERE ended_at IS NULL AND missed_at IS NULL;

ALTER TABLE conversations ADD COLUMN due_at timestamptz; -- the first target that runs or was missed
CREATE INDEX conversations_due ON conversations (due_at) WHERE due_at IS NOT NULL;

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN ('assignment', 'mention', 'message', 'unassigned', 'due'));
ALTER TABLE notification_settings DROP CONSTRAINT notification_settings_kind_check,
    ADD CONSTRAINT notification_settings_kind_check CHECK (kind IN ('assignment', 'mention', 'message', 'unassigned', 'due'));
