# C1: Contacts and companies, implementation plan

> **For agentic workers:** steps use checkboxes. Build one task after another.

**Goal:** 25 operations of the compatible API about contacts and companies work, with pages for them.

**Architecture:** `internal/contacts` has the tables' queries and both APIs. One function, `allow`, decides who may do what. The web app uses the compatible API where it can, and five operations of our own elsewhere.

**Tech stack:** Go, PostgreSQL with `pg_trgm`, `golang.org/x/net/html`, Vue.

**Spec:** [C1 design](../specs/2026-12-30-c1-contacts-companies-design.md)

## Global constraints

- Ids are 24 hexadecimal digits from a random source.
- Custom attributes, tags and segments are refused with 400, never ignored.
- Only administrators delete. Notes are for teammates only.
- Interface text in all five languages. Pages work by keyboard, on a phone, in dark and light.

## Review focus

- Two requests at once don't make one user twice or merge one lead twice.
- A lead's "no email" survives a merge.
- `javascript:` never becomes a link, and HTML in names and notes shows as text.
- `%` and `_` in a search are plain characters.
- An `external_id` such as `notes` or `companies` is found by its own address.

## Task 1: Contract and server

**Files:** `api/*`, `internal/store/migrations/0002_contacts.sql`, `internal/contacts/*`, `internal/auth/admins.go`, `internal/server/{server.go,contacts_test.go,server_test.go}`

- [ ] Every answer is decoded into the generated type, without unknown fields.
- [ ] Every operation answers 401 to someone who is signed out.
- [ ] Every search operator and each kind of wrong value has a case.

## Task 2: Mock server

**Files:** `web/mock/{data.ts,handlers.ts,server.test.ts}`

- [ ] The new operations keep what is written, so that the pages can be tried without a server.

## Task 3: Pages

**Files:** `web/src/contacts/*`, `web/src/ui/ConfirmDialog.vue`, `web/src/router.ts`, `web/src/locales/*`, `web/e2e/contacts.spec.ts`

- [ ] Lists with search and pager, profile and company in the large dialog, small dialogs to create, edit, attach, merge and delete.
- [ ] Browser tests: a whole path from a new contact to a merge, a member who can't delete, and `checkPage` in three languages.

## Task 4: Documents

**Files:** `docs/compat/decisions.md`, `docs/paths/README.md`
