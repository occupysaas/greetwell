# C2: Attributes, tags and segments — Design

Issue: [#7](https://github.com/occupysaas/greetwell/issues/7)  
Branch: `c2-attributes-tags-segments`

## Overview

C2 adds custom data attributes, workspace tags, and saved segments across contacts, companies, and conversations. Everything works in the web app, lists, the compatible API (Intercom 2.14 from `intercom/Intercom-OpenAPI`, commit `5b910908fe227659f32c6c986b3944c04043e3a8`), and future automatic rules (V8). Bulk campaigns are out of scope.

## Decisions

### 1. Segment evaluation and cached counts (open decision from brief)

- **Live evaluation for lists and API reads:** A segment stores a validated predicate AST (the same filter structure as `internal/compat` search queries: `AND`/`OR` groups up to 2 levels deep and leaf comparisons on built-in columns, defined custom attributes, and tags). Every segment list query (`GET /contacts/{id}/segments`, `GET /companies/{id}/segments`, `GET /companies?segment_id=...`, `POST /contacts/search` by `segment_id`, and the app's contact/company segment filters) compiles the AST through an allowlisted SQL builder with bound parameters — never raw SQL interpolation — and executes live against PostgreSQL with GIN indexes on `custom_attributes` JSONB and btree indexes on tag join tables.
- **Cached membership counts:** Each segment stores `cached_count` and `counted_at`. Writes to contacts, companies, or contact/company tags clear `counted_at` (or counts expire after 60 seconds), and reads with `include_count=true` (or the app's segment list) refresh stale counts in SQL and persist the new `cached_count`/`counted_at`.

### 2. Access isolation and hidden conversations

- **No conversation leakage in counts or tag lists:** A cached count is identical for every reader, so segment predicates are strictly restricted to `contact` and `company` fields, custom attributes, and contact/company tags. Segment predicates may never reference conversations, conversation tags, or conversation attributes (refused with `400`).
- **Per-reader conversation counts:** `GET /api/greetwell/1/tags` and `GET /api/greetwell/1/inbox-views` compute conversation counts per tag **live for the requesting user** using `u.Access.ConversationsSQL("c", u.Number)`. A role with `conversations: "own"` (or `"team"` or `"none"`) never sees counts, tag filter matches, or tag mutations for conversations it cannot open (`404` on hidden conversations, matching Decision 28).
- **Contact/company visibility:** `GET /segments*`, `GET /contacts/{id}/tags`, `GET /contacts/{id}/segments`, `GET /companies/{id}/segments`, and contact/company counts in `GET /api/greetwell/1/tags` require `access.SeeContacts`. `GET /tags` and `GET /tags/{id}` require either `access.SeeContacts` or conversation access (`NeedConversations()`), and return only `{type, id, name}` without counts.
- **Schema and tag mutation rights:**
  - Creating and updating custom attribute definitions (`POST /data_attributes`, `PUT /data_attributes/{id}`) is administrator-only, because definitions govern the workspace schema.
  - Creating a tag by name (`POST /tags` with `{name}`) is allowed for teammates with `write_contacts` or `write_conversations`. Renaming an existing tag (`POST /tags` with `{id, name}`) or deleting a tag (`DELETE /tags/{id}`) is administrator-only so a restricted role cannot alter or strip tags on conversations it cannot see.
  - Attaching/detaching tags on contacts or companies requires `write_contacts`; attaching/detaching tags on conversations requires `write_conversations` plus conversation visibility (`ConversationsSQL`).
  - Creating, updating, and deleting saved segments requires `write_contacts`.

### 3. Custom attribute types and validation

- Custom attributes are defined per `model` (`contact`, `company`, or `conversation`) with `name` (`^[a-zA-Z0-9_-]{1,100}$`, case-insensitively unique per model, never colliding with built-in fields), `label`, optional `description`, `data_type` (`string`, `integer`, `float`, `boolean`, `date`), optional `options` (for `string` / Intercom `data_type: "options"`), `messenger_writable`, and `archived`.
- Built-in Intercom attributes are returned alongside custom attributes on `GET /data_attributes` (`custom: false` vs `custom: true`).
- Setting `custom_attributes` on contacts, companies, or conversations validates every key against defined, non-archived attributes for that model and validates value types strictly (`string` <= 255 chars and in `options` if defined; `integer` whole `int64`; `float` finite `float64`; `boolean`; `date` whole Unix seconds `0..LastSecond`; `null` removes the key). Unknown or archived attribute names return `400`.
- Updating a record merges sent keys into its stored `custom_attributes` JSONB object and deletes keys explicitly set to `null`. Merging a lead into a user (`POST /contacts/merge`) carries the lead's `contact_tags` and fills only missing `custom_attributes` keys on the user (Decision 7).

## Database Schema (`0015_attributes_tags_segments.sql`)

Numbered `0015` (leaving `0014` for R1 `#63`):

- `custom_attributes jsonb NOT NULL DEFAULT '{}'` + GIN (`jsonb_path_ops`) index on `contacts`, `companies`, and `conversations`.
- `data_attributes` table (`id`, `model`, `name`, `label`, `description`, `data_type`, `options text[]`, `messenger_writable`, `archived`, `created_by`, `created_at`, `updated_at`) with unique index on `(model, lower(name))`.
- `tags` (`id`, `name`, `created_at`, `updated_at`) with unique index on `lower(name)`.
- `contact_tags`, `company_tags`, `conversation_tags` join tables with btree indexes on `(tag_id, <entity_id>)` and `live_changed` triggers.
- `segments` (`id` 24-hex, `seq`, `model` in `contact|company`, `person_type` in `contact|user|company`, `name`, `query jsonb`, `cached_count`, `counted_at`, `created_at`, `updated_at`) with unique index on `(model, lower(name))`.

## API Surface

### Compatible API (`api/operations.json`, moved from `planned.C2` to `built.C2`)
All 16 Intercom 2.14 operations:
- `GET /data_attributes`, `POST /data_attributes`, `PUT /data_attributes/{data_attribute_id}`
- `GET /tags`, `POST /tags` (create/rename, bulk tag contacts, tag/untag companies), `GET /tags/{tag_id}`, `DELETE /tags/{tag_id}`
- `POST /contacts/{contact_id}/tags`, `DELETE /contacts/{contact_id}/tags/{tag_id}`, `GET /contacts/{contact_id}/tags`
- `POST /conversations/{conversation_id}/tags`, `DELETE /conversations/{conversation_id}/tags/{tag_id}`
- `GET /segments`, `GET /segments/{segment_id}`, `GET /contacts/{contact_id}/segments`, `GET /companies/{company_id}/segments`

Plus upgrades to existing C1/V1 compatible endpoints:
- `custom_attributes` read/write on contacts, companies, and conversations; `tags` populated on contacts, companies, and conversations; `segments` populated on companies.
- `POST /contacts/search` supports `custom_attributes.<name>`, `tag_id`, and `segment_id`.
- `GET /companies` supports `tag_id` and `segment_id`.
- `POST /conversations/search` supports `tag_ids` and `custom_attributes.<name>`.

### Greetwell's Own API (`api/own.json`)
- `GET /api/greetwell/1/tags` (with role-scoped `conversations` count + `contacts`/`companies` counts)
- `GET /api/greetwell/1/segments`, `POST /api/greetwell/1/segments`, `PUT /api/greetwell/1/segments/{id}`, `DELETE /api/greetwell/1/segments/{id}`
- Optional `tag` and `segment` query params on `GET /api/greetwell/1/contacts` and `GET /api/greetwell/1/companies`
- Optional `tag` query param on `GET /api/greetwell/1/inbox`, `tags` field on `InboxItem`, and role-scoped `tags` counts on `GET /api/greetwell/1/inbox-views`

## Web App UI

- **Admin (`web/src/admin`):** Attributes & Tags management tab in Team/Settings (create/edit/archive custom attributes; create/rename/delete tags).
- **Contacts & Companies (`web/src/contacts`):** Segment filter selector & segment editor modal, tag filter, inline tag attach/detach and custom attribute editing/display in `ContactProfile`, `ContactForm`, `CompanyProfile`, and `CompanyForm`.
- **Inbox (`web/src/inbox`):** Tag filter in inbox views + inline conversation tag attach/detach and custom attributes display/editing in `ConversationView`.
- All UI strings translated across all 5 locales (`en`, `de`, `fr`, `he`, `pt-BR`), full keyboard navigation, dark/light themes, and RTL support.
