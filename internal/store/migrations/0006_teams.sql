CREATE TABLE teams (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text NOT NULL CHECK (name <> ''),
    distribution text NOT NULL CHECK (distribution IN ('manual', 'round_robin', 'load_balanced')),
    most         integer CHECK (most IS NULL OR (most > 0 AND distribution = 'load_balanced')) -- open conversations for each person
);
CREATE UNIQUE INDEX teams_name ON teams (lower(name));
CREATE TABLE team_members (
    team   bigint NOT NULL REFERENCES teams ON DELETE CASCADE,
    person bigint NOT NULL REFERENCES users (number) ON DELETE CASCADE,
    given  timestamptz, -- when they last got a conversation by themselves
    PRIMARY KEY (team, person)
);
CREATE INDEX team_members_person ON team_members (person);

ALTER TABLE users ADD COLUMN away boolean NOT NULL DEFAULT false,
    ADD COLUMN hands_over boolean NOT NULL DEFAULT false; -- answers go back to the team meanwhile

ALTER TABLE conversations ADD COLUMN team bigint REFERENCES teams ON DELETE SET NULL,
    ADD COLUMN queued boolean NOT NULL DEFAULT false; -- waits until someone in the team is free
CREATE INDEX conversations_team ON conversations (team);
CREATE INDEX conversations_queued ON conversations (id) WHERE queued;

ALTER TABLE conversation_parts ADD COLUMN assigned_team bigint REFERENCES teams ON DELETE SET NULL,
    ADD COLUMN unassigned boolean NOT NULL DEFAULT false;
UPDATE conversation_parts SET unassigned = true WHERE kind = 'assignment' AND assigned_to IS NULL;
CREATE INDEX conversation_parts_assigned_team ON conversation_parts (assigned_team) WHERE assigned_team IS NOT NULL;

ALTER TABLE roles DROP CONSTRAINT roles_conversations_check,
    ADD CONSTRAINT roles_conversations_check CHECK (conversations IN ('all', 'team', 'own', 'none'));
