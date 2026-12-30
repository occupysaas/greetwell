-- What teammates may do who aren't administrators. internal/access knows the values.
CREATE TABLE roles (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          text NOT NULL CHECK (name <> ''),
    standard      boolean NOT NULL DEFAULT false, -- for new people. It can't be deleted
    conversations text NOT NULL CHECK (conversations IN ('all', 'own', 'none')),
    permissions   text[] NOT NULL
);
CREATE UNIQUE INDEX roles_name ON roles (lower(name));
CREATE UNIQUE INDEX roles_standard ON roles (standard) WHERE standard;
INSERT INTO roles (name, standard, conversations, permissions)
    VALUES ('Member', true, 'all', '{write_conversations,see_contacts,write_contacts}');

-- Administrators have no role, because they may do everything.
ALTER TABLE users ADD COLUMN role bigint REFERENCES roles;
UPDATE users SET role = (SELECT id FROM roles WHERE standard) WHERE NOT administrator;
ALTER TABLE users ADD CHECK (administrator = (role IS NULL));
CREATE INDEX users_role ON users (role);
