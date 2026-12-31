# H1: Help center, design

- **Issue:** [#25](https://github.com/occupysaas/greetwell/issues/25)
- **Status:** Approved by the maintainer on 2026-12-30 (comment `#8240973262`), with the permission requirement below.
- **Source:** Intercom's MIT-licensed API description (`intercom/Intercom-OpenAPI` `descriptions/2.14` at `5b910908fe227659f32c6c986b3944c04043e3a8`, operations listed under `H1` in `api/operations.json`) for the compatible `/articles`, `/help_center/collections` and `/help_center/help_centers` routes. The editor adapts the ProseMirror rich-text editor from the Apache-2.0 sibling project `occupysaas/sophidora` at `5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44` (recorded in `NOTICE`). Public `/help/` pages, `/widget/help/search`, and `/api/greetwell/1/help/...` are our own design.

## Goal

A team writes, orders, and publishes help articles organized into collections on a public, search-engine-readable `/help/` site, manages them via the Intercom-compatible API and the web app, and lets the website widget search published articles via `/widget/help/search`.

## Decided by the maintainer

1. **Editor:** Reuse Sophidora's Apache-2.0 ProseMirror editor approach (recorded with commit `5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44` in `NOTICE`), kept decoupled from Sophidora's wiki-specific blocks, and paired with `internal/richtext.Clean` server-side HTML sanitization on every save so zero untrusted HTML reaches the public `/help/` site.
2. **Permission:** Add a dedicated permission `write_help_center` ("Write and publish help articles"). An article is public, so not everyone who answers customers should be able to publish one. Administrators have it by default, and no other role has it at first (like shared replies in decision 41).
3. **Migration number:** `0015_help_center.sql` (`0014` is reserved for R1 `#63`; re-check against `main` before merge).

## Out of scope

- Multiple languages per article/collection (`H3`). Single default locale (`en`); `translated_content` is rejected with `400` (`parameter_invalid`) when non-empty/non-null so callers never silently lose translations.
- Live publishing from Sophidora (`H2`).

## Access model

- **Public visitors (unauthenticated):** May read `/help/`, `/help/collections/{slug}`, `/help/articles/{slug}`, `/help/sitemap.xml`, and `GET /widget/help/search` ONLY when the help center's `website_turned_on` is `true`, and ONLY for articles with `state = 'published'`. Drafts return `404` on `/help/articles/{slug}` and never appear in collection listings, `/help/sitemap.xml`, or `/widget/help/search`.
- **Signed-in teammates without `write_help_center`:** May read help centers, collections, and **published** articles (read-only in `/app/help` and `GET` endpoints). Draft articles are invisible to them (`404` on `GET /articles/{id}` and excluded from lists/search, matching decision 28). Every write operation (`POST`/`PUT`/`DELETE` on articles, collections, reordering, or help center settings) returns `403` (`action_forbidden`).
- **Administrators and roles with `write_help_center`:** Full read (drafts and published) and full write/order/publish/unpublish/delete access across collections, articles, and help center settings.

## Data model (`0015_help_center.sql`)

1. **`help_centers`**: seeded with default row `id = 1`, `identifier = 'help'`, `display_name = 'Help Center'`, `website_turned_on = true`, `default_locale = 'en'`.
2. **`help_collections`**: `id`, `help_center_id`, `parent_id` (nullable self-FK, cycle-free), `name` (up to 255 chars), `description` (up to 2,000 chars), `slug` (unique per help center, URL-safe ASCII/Unicode slug with deterministic collision suffixing), `position` (`order` in Intercom API), `created_at`, `updated_at`, plus `live_changed('help_collection', 'id')` trigger.
3. **`help_articles`**: `id`, `help_center_id`, `collection_id` (nullable FK to `help_collections` `ON DELETE SET NULL`), `author_id` (FK to `users(number)`), `title` (up to 255 chars), `slug` (unique per help center), `description` (up to 1,000 chars), `body_html` (sanitized via `internal/richtext.Clean`, up to 200,000 chars), `body_text` (extracted via `internal/richtext.Text`), `state` (`draft` | `published`), `position`, `published_at`, `search_words` (`tsvector` maintained by trigger using `words_of(concat_ws(' ', title, description, body_text))` from `0011_search.sql` with GIN index), `created_at`, `updated_at`, plus `live_changed('help_article', 'id')` trigger.

## API surface

### Intercom-compatible API (moved from `planned.H1` to `built.H1` in `api/operations.json`)
- `GET /articles`, `POST /articles`, `GET /articles/{article_id}`, `PUT /articles/{article_id}`, `DELETE /articles/{article_id}`, `GET /articles/search`
- `GET /help_center/collections`, `POST /help_center/collections`, `GET /help_center/collections/{collection_id}`, `PUT /help_center/collections/{collection_id}`, `DELETE /help_center/collections/{collection_id}`
- `GET /help_center/help_centers`, `GET /help_center/help_centers/{help_center_id}`

### Greetwell's own API (`api/own.json`)
- `GET /widget/help/search`: unauthenticated public search (`q`, optional `limit` 1..20, default 10) returning published articles (`id`, `title`, `description`, `slug`, `url`, `collectionName`, `snippet`) matching `words_of(q)`. Never returns drafts; returns empty list when `website_turned_on` is `false`.
- `GET /api/greetwell/1/help/center`, `PUT /api/greetwell/1/help/center`: read/update default help center (`displayName`, `websiteTurnedOn`).
- `GET /api/greetwell/1/help/collections`, `POST /api/greetwell/1/help/collections`, `PUT /api/greetwell/1/help/collections/{id}`, `DELETE /api/greetwell/1/help/collections/{id}`, `PUT /api/greetwell/1/help/collections/order`.
- `GET /api/greetwell/1/help/articles`, `POST /api/greetwell/1/help/articles`, `GET /api/greetwell/1/help/articles/{id}`, `PUT /api/greetwell/1/help/articles/{id}`, `DELETE /api/greetwell/1/help/articles/{id}`, `PUT /api/greetwell/1/help/articles/order`.

### Public SEO site (`/help/`)
- `GET /help` -> 301/302 redirect to `/help/`
- `GET /help/`: semantic HTML home page listing collections (with published article counts), uncategorized published articles, and server-side search (`?q=...`).
- `GET /help/collections/{slug}`: semantic HTML collection page listing ordered published articles in that collection and sub-collections.
- `GET /help/articles/{slug}`: semantic HTML article page with `<title>`, `<meta name="description">`, `<link rel="canonical">`, breadcrumb navigation, and sanitized `body_html` (strictly `state = 'published'`, `404` otherwise).
- `GET /help/sitemap.xml`: valid XML sitemap listing `/help/`, published collections, and published articles ONLY (zero drafts).
- Strict CSP (`default-src 'self'; style-src 'self' 'unsafe-inline'` avoided by serving `/help/style.css` as same-origin CSS so existing `default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'` applies unchanged!).

## Admin UI (`web/src/help`)

- New navigation item **"Help center"** (`/help` in SPA under `/app/help`), visible to all signed-in teammates (read-only unless `session.may('write_help_center')`).
- Follows Greetwell UI/UX guidelines (`docs/agents.md`):
  - Tailwind tabs (`TabList`/`TabPanel`) for **Articles**, **Collections**, and **Settings** (settings tab shown to writers/admins).
  - Small modals (`FormDialog`) for creating/editing collections and settings; larger modal (`AppDialog` with top-right X, non-click-outside-close) for writing/editing articles with the ProseMirror rich-text editor (`ArticleEditor.vue`, adapted from Sophidora's ProseMirror editor with keyboard roving toolbar, Markdown input rules, headings, lists, links, code, quotes, undo/redo) and read-only article preview for non-writers.
  - Explicit move up/down ordering controls for collections and articles (keyboard accessible).
  - Publish / Unpublish toggle, filter by state (`all`/`published`/`draft` for writers) and collection, search input, loaders during fetch/save, pagination (`<= 100` items), and direct link to public `/help/`.
  - All 5 locales (`en`, `de`, `fr`, `he`, `pt-BR`), light/dark mode, RTL (`he`), and `axe-core` compliance.
