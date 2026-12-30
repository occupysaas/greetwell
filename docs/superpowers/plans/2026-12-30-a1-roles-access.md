# A1: Roles and access, implementation plan

**Goal:** roles that decide what a teammate sees and does, in one place.

**Architecture:** `internal/access` decides. `internal/auth` stores roles and people and loads the rights with each request.

**Spec:** [A1 design](../specs/2026-12-30-a1-roles-access-design.md)

## Review focus

- A path that forgets to ask, also one that is added later.
- Someone raises their own rights, or a token does.
- A count or a search tells that a hidden conversation exists.
- The last administrator disappears.

## Tasks

- [x] **1. Rights:** `internal/access`, `0005_roles.sql`, contacts, conversations and files ask it. Test with a role that allows nothing over every route.
- [x] **2. People and roles:** the operations in `internal/auth/people.go` and `roles.go`, `GET /me`, `GET /admins/{admin_id}`, the contract.
- [x] **3. Pages:** `web/src/admin`, buttons follow the rights, five languages, the mock server, browser tests.
