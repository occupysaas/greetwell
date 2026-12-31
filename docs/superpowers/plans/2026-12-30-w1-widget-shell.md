# W1: Widget for websites, implementation plan

**Goal:** deliver a fast, Shadow-DOM-isolated, accessible, translatable embeddable website widget shell (`<= 3 KiB` gzip loader, `<= 25 KiB` gzip widget), its public config & script endpoints, administrator customization UI, and optional sanitized `window.intercomSettings` adapter.

**Architecture:** Migration `0016_widget.sql` adds the single-row `widget_settings` table. `internal/widget` serves `GET/PUT /api/greetwell/1/widget/settings` (administrator-only, audited via `audit.WidgetChanged`), public `GET /widget/config` (CORS + origin allowlist), and `/widget/{loader,widget}.js` embedded from `widget/dist/` (`widget/embed.go`). `widget/` builds zero-dependency vanilla TypeScript bundles via `widget/build.mjs` enforcing gzip size budgets. `web/src/admin/WidgetSettings.vue` + `WidgetForm.vue` provide the administrator UI inside `TeamPage.vue`.

**Spec:** [W1 design](../specs/2026-12-30-w1-widget-shell-design.md)

## Decisions

- Loader budget is `<= 3 KiB` gzip; widget bundle budget is `<= 25 KiB` gzip, checked automatically during build and unit tests.
- Style isolation uses Shadow DOM (`:host { all: initial }`); all text uses `textContent` / DOM APIs (zero `innerHTML`).
- `window.greetwellSettings` is canonical; `window.intercomSettings` is opt-in and restricted to the 7 documented keys cited in the spec.
- `/widget/*` responses set `Cross-Origin-Resource-Policy: cross-origin` and `X-Content-Type-Options: nosniff`; all other routes keep `Cross-Origin-Resource-Policy: same-origin`.

## Review focus

- Any non-admin able to read or change `/api/greetwell/1/widget/settings`, or any non-public data leaking into `GET /widget/config`.
- XSS or prototype pollution via `window.greetwellSettings`, `window.intercomSettings`, `custom_launcher_selector`, or stored title/greeting.
- Allowed-origin CORS bypass or unintended `Cross-Origin-Resource-Policy: cross-origin` on non-widget routes.
- Hostile host CSS breaking widget layout or widget styles leaking onto the host page.
- Bundle size regressions above 3 KiB / 25 KiB gzip.

## Tasks

- [x] **1. Storage, audit & OpenAPI contract:** migration `0016_widget.sql`, `audit.WidgetChanged`, `internal/httpapi` `/widget` exemption, `api/own.json` + generated OpenAPI/Go/TS types.
- [x] **2. Go widget service & server wiring:** `internal/widget` (`GET/PUT /api/greetwell/1/widget/settings`, `GET /widget/config`, `/widget/*` static serving with cross-origin CORP), `internal/server` & `cmd/greetwell` wiring, Go + Postgres 18 tests.
- [x] **3. Embeddable widget (`widget/`):** `settings.ts`, `i18n.ts`, `styles.ts`, `widget.ts`, `loader.ts`, `build.mjs` (with gzip budget check), `embed.go`, `Dockerfile` & `web/package.json` integration, Vitest unit & budget tests.
- [x] **4. Admin UI & locales (`web/`):** `WidgetSettings.vue`, `WidgetForm.vue`, `TeamPage.vue` tab, `LogList.vue` field formatting, all 5 locale files (`en`, `de`, `fr`, `pt-BR`, `he`), mock server handlers & contract tests.
- [x] **5. Playwright E2E & docs:** `web/e2e/widget.spec.ts` (desktop + phone, hostile host CSS, keyboard trap, RTL `he`, dark mode, `axe-core`), `docs/compat/decisions.md`, full local verification gate.
