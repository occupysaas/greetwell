# W1: Widget for websites, design

- **Issue:** [#18](https://github.com/occupysaas/greetwell/issues/18)
- **Status:** Approved by the maintainer on 2026-12-30 (`#issuecomment-8240972874`), with the download limits, Shadow DOM isolation, opt-in `window.intercomSettings` adapter, and per-setting public documentation citations below.
- **Source:** Clean-room implementation per [CLEAN_ROOM.md](../../../CLEAN_ROOM.md). Zero Intercom widget code, styles, icons, images, or product text were inspected or copied; zero Chatwoot or Zammad code was read. Every optional Intercom widget setting key we accept is cited to its public documentation page below and described in our own words.

## Goal

A company pastes one `<script>` tag into any website to show a fast, accessible support launcher and widget shell. Host page styles cannot break the widget, and widget styles never leak into the host page. Administrators customize colors, position, padding, title, greeting, enabled languages, allowed origins, and optional Intercom settings compatibility from Greetwell's admin UI.

Live visitor conversations (`W3`) and verified visitor identity (`W2`) are explicitly out of scope; W1 establishes the embeddable shell, public config contract, settings storage, admin UI, and clean-room size/isolation/accessibility foundation they build upon.

## Decided by the maintainer

1. **Largest download size accepted (enforced in tests and build):**
   - **Bootstrap loader (`/widget/loader.js`):** **<= 3 KiB gzip**. Zero external dependencies; detects its own origin, queues early `window.Greetwell(...)` calls, and asynchronously loads `/widget/widget.js`.
   - **Widget bundle (`/widget/widget.js`):** **<= 25 KiB gzip**. Vanilla TypeScript with zero runtime dependencies, zero third-party fonts or CDNs.
   - **Style isolation:** **Shadow DOM** (`attachShadow({ mode: 'open' })` with `:host { all: initial }` reset) so hostile host CSS cannot distort the widget and widget CSS never leaks into the host page.
2. **Intercom widget settings compatibility (`window.intercomSettings`):**
   - Canonical configuration object is `window.greetwellSettings`.
   - Opt-in compatibility adapter (`intercom_compat: true` in admin settings, or `data-compat="intercom"` on the script tag, or `window.greetwellSettings.compat = "intercom"`) reads a strict allowlist of documented layout and language keys from `window.intercomSettings` so sites migrating from Intercom can swap one script tag without rewriting their page settings object. Every visitor-supplied value is strictly validated and sanitized; unrecognized or malformed keys are ignored.

## Clean-room provenance for accepted `window.intercomSettings` keys

Per [CLEAN_ROOM.md](../../../CLEAN_ROOM.md), each accepted `window.intercomSettings` key is described below in our own words alongside the public Intercom documentation page that defines it:

| Key | Accepted type & validation | Behavior in Greetwell (own words) | Public documentation source |
|---|---|---|---|
| `app_id` | Non-empty string, `1..64` ASCII `[A-Za-z0-9_-]` | Optional workspace/app identifier carried through to public config lookup when present; ignored if invalid. | [Install Intercom on your web app](https://developers.intercom.com/installing-intercom/web/installation) |
| `alignment` | Enum `'left' \| 'right'` | Chooses which bottom horizontal corner of the viewport holds the floating launcher button and dialog panel (overrides admin default when valid). | [Attributes and objects (Web Messenger)](https://developers.intercom.com/installing-intercom/web/attributes-objects) |
| `horizontal_padding` | Finite integer clamped to `0..200` (px) | Horizontal offset in pixels from the chosen side edge on desktop viewports; ignored on narrow mobile viewports where the dialog opens as a full-screen sheet. | [Attributes and objects (Web Messenger)](https://developers.intercom.com/installing-intercom/web/attributes-objects) |
| `vertical_padding` | Finite integer clamped to `0..200` (px) | Vertical offset in pixels from the bottom edge of the viewport on desktop viewports. | [Attributes and objects (Web Messenger)](https://developers.intercom.com/installing-intercom/web/attributes-objects) |
| `custom_launcher_selector` | Safe CSS selector string (`1..120` chars matching allowlisted selector characters; validated via `document.querySelectorAll` inside `try/catch`) | Binds click listeners to matching host elements so clicking a site's own button toggles the widget dialog. Never parsed as HTML or executed as script. | [Attributes and objects (Web Messenger)](https://developers.intercom.com/installing-intercom/web/attributes-objects) |
| `hide_default_launcher` | Boolean (`true` / `false`) | When `true`, hides Greetwell's floating launcher button so the host site can trigger the widget via `custom_launcher_selector` or `window.Greetwell('show')`. | [Attributes and objects (Web Messenger)](https://developers.intercom.com/installing-intercom/web/attributes-objects) |
| `language_override` | String matching an enabled Greetwell locale code (`en`, `de`, `fr`, `pt-BR`, `he`, or base language tag such as `pt` -> `pt-BR`) | Forces the widget interface language and text direction (`rtl` for `he`, `ltr` otherwise) instead of using `navigator.language` or the admin default. | [Attributes and objects (Web Messenger)](https://developers.intercom.com/installing-intercom/web/attributes-objects) and [Localize the Messenger to work with multiple languages](https://www.intercom.com/help/en/articles/180-localize-the-messenger-to-work-with-multiple-languages) |

No other `window.intercomSettings` fields (such as user identity or custom attributes) are processed in W1; visitor identity is deferred to `W2`.

## Public widget script & config surface

- `GET /widget/loader.js`: serves the <= 3 KiB gzip bootstrap loader (`application/javascript; charset=utf-8`, `X-Content-Type-Options: nosniff`, `Cross-Origin-Resource-Policy: cross-origin`).
- `GET /widget/widget.js`: serves the <= 25 KiB gzip Shadow DOM widget shell with the same cross-origin script headers.
- `GET /widget/config`: public, unauthenticated JSON endpoint returning **only** safe appearance, greeting, language, and compatibility flags (`enabled`, `accent_color`, `background_color`, `position`, `horizontal_padding`, `vertical_padding`, `title`, `greeting`, `default_language`, `languages`, `intercom_compat`, `rtl_languages`). Never returns `allowed_origins`, internal IDs, teammate data, customer data, or private notes.
  - When `allowed_origins` is empty, `Access-Control-Allow-Origin: *` is returned.
  - When `allowed_origins` is non-empty and an `Origin` header is present, only an exact match receives `Access-Control-Allow-Origin: <origin>` + `Vary: Origin`; non-matching origins receive `403`.
- All non-widget paths (`/app/*`, `/api/*`, compatible API) keep `Cross-Origin-Resource-Policy: same-origin` untouched.

## Admin API & audit log

- `GET /api/greetwell/1/widget/settings`: administrator-only (`auth.RequireAdministrator`). Returns full settings including `allowed_origins` and `intercom_compat`.
- `PUT /api/greetwell/1/widget/settings`: administrator-only (`auth.RequireAdministrator`). Strictly validates hex colors (`^#[0-9a-fA-F]{6}$`), position (`left|right`), paddings (`0..200`), title (`1..80`, no control chars), greeting (`0..300`, no control chars), default language (supported locale), enabled languages (non-empty subset containing default language), and allowed origins (up to 50 `http(s)://host[:port]` origins with no path/query/fragment/userinfo). Writes `audit.WidgetChanged` (`widget_changed`, kind `settings`) in the same database transaction whenever any field changes.

## Storage

Migration `0016_widget.sql` (leaving `0014` for R1 `#63`) adds the single-row `widget_settings` table (`only_one boolean PRIMARY KEY DEFAULT true CHECK (only_one)`) seeded with accessible defaults (`enabled = true`, `accent_color = '#1a56db'`, `background_color = '#ffffff'`, `position = 'right'`, paddings `20`, title `'Support'`, greeting `'Hi! How can we help?'`, `default_language = 'en'`, all 5 locales enabled, `allowed_origins = '{}'`, `intercom_compat = false`).

## Accessibility, RTL & mobile behavior

- Launcher button has `type="button"`, `aria-haspopup="dialog"`, `aria-expanded`, and a localized `aria-label`, with a `>= 48x48px` touch target.
- Panel uses `role="dialog"`, `aria-modal="true"`, `aria-labelledby`, moves focus inside on open, traps `Tab`/`Shift+Tab` while open, closes on `Escape`, and returns focus to the triggering launcher button.
- Foreground text color on the accent button/header and panel surface is automatically chosen for WCAG AA contrast (`>= 4.5:1`).
- Supports all 5 Greetwell languages (`en`, `de`, `fr`, `pt-BR`, `he`), setting `dir="rtl"` inside the Shadow DOM root when Hebrew (`he`) is active.
- On narrow viewports (`<= 640px`), the open dialog fills the viewport cleanly without horizontal overflow and respects safe-area insets.
- All user/config text is rendered exclusively with `textContent` / DOM APIs (zero `innerHTML` with untrusted content).

## Admin UI (`web/src/admin/`)

- Adds a **Widget** tab to the administrator `Team` page (`TeamPage.vue`).
- `WidgetSettings.vue` displays current settings, a live preview card, a copyable 1-line `<script>` embed snippet, and an Edit button opening `WidgetForm.vue` (modal dialog using `FormDialog`).
- All strings are translated across all 5 locales (`en`, `de`, `fr`, `pt-BR`, `he`), passing `npm run check:locales`.

## Out of scope

- Live visitor conversations and message sending (`W3`).
- Signed visitor identity (`W2`).
- Help center search inside the widget (`H1` / future widget integration).

## Tests

- **Go + Postgres 18 (`internal/widget`, `internal/server`, `internal/httpapi`):**
  - Access control: anonymous and non-administrator teammates get `401`/`403` on `GET`/`PUT /api/greetwell/1/widget/settings`.
  - Validation: rejects invalid hex colors, out-of-range padding, invalid position, control characters, unsupported language, default language omitted from enabled languages, and malformed/path-bearing allowed origins.
  - Public config: accessible anonymously, exposes zero private fields, enforces `allowed_origins` CORS (`403` for disallowed origins), serves `/widget/loader.js` and `/widget/widget.js` with `Cross-Origin-Resource-Policy: cross-origin` and `X-Content-Type-Options: nosniff`.
  - Audit log: changing settings writes `widget_changed` with field diffs; no-op save writes nothing.
  - OpenAPI parity: `TestContract` passes with zero drift.
- **Widget & Web (`widget/test`, `web/`):**
  - Settings parser, `intercomSettings` opt-in & sanitization, locale/RTL resolution, Shadow DOM mounting, keyboard trap + Escape focus return, automated gzip size budget check (`loader.js <= 3 KiB`, `widget.js <= 25 KiB`).
  - `typecheck`, `check:locales`, `check:licenses`, `npm test` (including mock contract tests), `npm run build`.
- **Playwright E2E (`web/e2e/widget.spec.ts`, desktop + phone):**
  - Admin edits widget settings via UI, verifies audit log, verifies non-admin cannot access.
  - Real embedded host page with hostile CSS verifies Shadow DOM isolation, keyboard navigation, RTL (`he`), dark mode, `intercomSettings` compatibility, and zero `axe-core` violations.
