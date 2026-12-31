# C2: Attributes, tags and segments — Implementation Plan

Spec: `docs/superpowers/specs/2026-12-30-c2-attributes-tags-segments-design.md`  
Issue: [#7](https://github.com/occupysaas/greetwell/issues/7) (`Closes #7`)

## Tasks

- [x] **Task 1 — Database migration (`0018_attributes_tags_segments.sql`)**
  - Add `custom_attributes jsonb NOT NULL DEFAULT '{}'` + GIN indexes on `contacts`, `companies`, and `conversations`.
  - Create `data_attributes`, `tags`, `contact_tags`, `company_tags`, `conversation_tags`, and `segments` tables with constraints, indexes, and `live_changed` triggers.

- [x] **Task 2 — OpenAPI contract (`api/operations.json`, `api/own.json`, codegen)**
  - Move all 16 `C2` operations from `planned` to `built` in `api/operations.json`.
  - Add Greetwell's own C2 endpoints and fields (`/api/greetwell/1/tags`, `/api/greetwell/1/segments*`, `tag`/`segment` filters, `InboxItem.tags`, `InboxViews.tags`) in `api/own.json`.
  - Run `npm run generate` in `api/` and `go generate ./internal/api`.

- [x] **Task 3 — Core custom attributes, tags, and segments (`internal/contacts` + `internal/compat`)**
  - Add float search kind support in `internal/compat/search.go` (`Float`) and dynamic field lookup (`Lookup func(string) (SearchField, bool)`) so `custom_attributes.<name>` compiles safely through bound parameters.
  - Implement `internal/contacts/attributes.go` (`GET/POST/PUT /data_attributes`, typed validation, JSONB merge helper exported for conversations).
  - Implement `internal/contacts/tags.go` (`GET/POST/DELETE /tags`, `GET /tags/{id}`, `POST/DELETE/GET /contacts/{id}/tags`, `GET /api/greetwell/1/tags` with live `ConversationsSQL` counts).
  - Implement `internal/contacts/segments.go` (`GET /segments`, `GET /segments/{id}`, `GET /contacts/{id}/segments`, `GET /companies/{id}/segments`, `/api/greetwell/1/segments*`, allowlisted AST compiler refusing any conversation fields, lazy 60s cached count refresh + write invalidation).
  - Upgrade `contact.go`, `company.go`, `search.go`, and `app.go` for `custom_attributes`, `tags`, `segments`, merge carry-over, `GET /companies?tag_id=&segment_id=`, and `POST /contacts/search` (`custom_attributes.*`, `tag_id`, `segment_id`).

- [x] **Task 4 — Conversation custom attributes, tags, search, and inbox integration (`internal/conversations`)**
  - Implement `POST /conversations/{id}/tags`, `DELETE /conversations/{id}/tags/{tag_id}` (enforcing `u.Access.ConversationsSQL` -> `404` on hidden conversations).
  - Support `custom_attributes` in `PUT /conversations/{id}` and populate `custom_attributes` + `tags` on `GET /conversations` and `GET /conversations/{id}`.
  - Support `tag_ids` and `custom_attributes.<name>` in `POST /conversations/search`.
  - Add `tag` filter to `GET /api/greetwell/1/inbox`, `tags` on `InboxItem`, and role-scoped `tags` open counts on `GET /api/greetwell/1/inbox-views`.
  - Update `internal/server/server_test.go` `declared()` for `/contacts/{contact_id}/{part}` (`tags`, `segments`).

- [x] **Task 5 — Comprehensive Go + Postgres 18 server tests (`internal/server/c2_test.go` + `contacts_test.go` + `conversations_test.go`)**
  - Test all 16 compatible API operations, typed custom attribute validation, unknown/archived attribute rejection, merge carry-over, SQL-injection-proof segment evaluation, cached count refresh/invalidation.
  - Explicit privacy/access regression test with an `OwnOnly` role (`conversations: "own"`) proving tag counts, inbox view counts, inbox tag filters, conversation search, and conversation tag mutations NEVER reveal hidden conversations, and segment definitions reject conversation predicates.
  - Verify `TestContract` and full `go test -race -count=1 ./...`.

- [x] **Task 6 — Web app UI, all 5 locales, Vitest, and Playwright E2E**
  - Add Admin Attributes & Tags management tab (`web/src/admin/AttributesTags.vue`), Segment filter & builder (`web/src/contacts/SegmentDialog.vue`), inline tag pickers & custom attribute editors on `ContactProfile`/`ContactForm`/`CompanyProfile`/`CompanyForm`/`ConversationView`, and tag filtering in `ContactsPage`/`CompaniesPage`/`InboxPage`.
  - Add all new i18n keys to `en.json`, `de.json`, `fr.json`, `he.json`, `pt-BR.json` and pass `check:locales`, `check:licenses`, `typecheck`, `vitest`, and `vite build`.
  - Add Playwright E2E test (`web/e2e/c2.spec.ts`) covering attributes, tags, segments, inbox tag filter, restricted role isolation, dark mode, RTL `he`, and `axe-core`.

- [x] **Task 7 — Docs, full verification gate, independent `@verifier` review, and PR**
  - Update `docs/compat/decisions.md` and `docs/known-gaps.md`.
  - Run full verification gate (DCO, Go `-race`, web checks, live Playwright E2E), obtain `@verifier` clearance, push to `wizzense:c2-attributes-tags-segments`, and open PR (`Closes #7`).
