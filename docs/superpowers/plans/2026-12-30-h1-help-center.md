# H1: Help center, implementation plan

**Goal:** write, order, and publish help articles on a public SEO-ready `/help/` site, serve the Intercom-compatible Help Center & Articles API, and search published articles from `/widget/help/search`.

**Architecture:** `internal/articles` owns collections, articles, help center settings, Intercom-compatible routes, Greetwell app routes, public `/help/` HTML + `sitemap.xml`, and `/widget/help/search`. `internal/access` adds `write_help_center`. `internal/richtext.Clean` sanitizes every article body on write. `web/src/help` provides the admin/reader UI using a ProseMirror editor adapted from Sophidora (`5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44`).

**Spec:** [H1 design](../specs/2026-12-30-h1-help-center-design.md)

## Review focus

- A draft article leaks on `/help/`, `/help/collections/{slug}`, `/help/articles/{slug}`, `/help/sitemap.xml`, `/widget/help/search`, or to a signed-in teammate without `write_help_center`.
- A teammate without `write_help_center` creates, edits, orders, publishes, unpublishes, or deletes an article, collection, or help center setting.
- Untrusted HTML (`<script>`, `<img onerror=...>`, `javascript:` links, `<svg onload=...>`) survives sanitization into `/help/articles/{slug}` or API responses.
- Public `/help/` routes fail to return `404` when `website_turned_on` is `false`, or violate strict CSP (`default-src 'self'`).
- A collection becomes its own parent or forms a cycle.
- Intercom-compatible schemas (`api/openapi.json`) diverge from handlers (`TestContract` and `web/mock/server.test.ts`).

## Tasks

- [x] **1. Schema, permission & contract:** migration `0015_help_center.sql`, `access.WriteHelpCenter` in `internal/access` & `RoleForm.vue`, `IsCompatible` excluding `/help` and `/widget`, `api/operations.json` (`H1` -> `built`), `api/own.json`, `npm run generate`, `NOTICE` update.
- [x] **2. Core & APIs (`internal/articles`):** collections CRUD + ordering + cycle check, articles CRUD + ordering + publish/unpublish + `richtext.Clean` + PostgreSQL `words_of` search, help centers list/retrieve/update, all 13 Intercom-compatible operations, Greetwell app operations, and `/widget/help/search`.
- [x] **3. Public SEO site (`/help/`):** server-rendered HTML templates for `/help/`, `/help/collections/{slug}`, `/help/articles/{slug}`, `/help/sitemap.xml`, and `/help/style.css`, strictly published-only and respecting `website_turned_on`.
- [x] **4. Server tests (`internal/server/articles_test.go`):** draft-leak tests (unauthenticated + non-writer), `403` permission tests (default Member role vs custom `write_help_center` role vs Admin), XSS sanitizer tests, FTS search + highlight tests, collection & article ordering, `sitemap.xml`, `website_turned_on = false`, and `TestContract`.
- [x] **5. Admin UI (`web/src/help`), mock server, 5 locales & Playwright E2E:** ProseMirror `ArticleEditor.vue` (adapted from Sophidora), `HelpPage.vue`, `CollectionForm.vue`, `ArticleDialog.vue`, `web/mock/` handlers + tests, `en`/`de`/`fr`/`he`/`pt-BR` locales, Playwright E2E (`web/e2e/help.spec.ts` covering admin editor + public `/help/`, desktop + phone, dark mode, RTL `he`, `axe-core`), and `docs/compat/decisions.md`.
