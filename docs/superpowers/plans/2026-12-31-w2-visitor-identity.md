# W2: Visitor identity, implementation plan

> **For agents:** build this task by task with superpowers:executing-plans or superpowers:subagent-driven-development.

**Goal:** the server knows which contact a widget speaks for, and nobody reads another person's conversations.

**Architecture:** `internal/widgetauth` turns `Authorization` into a `Visitor`: a stored hash for people who aren't signed in, a signed token for those who are. It owns `/widget/visitor`, the signing secrets and the one SQL condition that W3 uses. `internal/contacts` keeps everything that writes contacts. `widget/src/identity.ts` holds the browser's side.

**Tech stack:** Go, PostgreSQL 18, `go-jose/v4` (already shipped through `go-oidc`, becomes a direct dependency), TypeScript without packages in the widget, Vue in the app.

**Spec:** [W2 design](../specs/2026-12-31-w2-visitor-identity-design.md)

## Rules for every task

- A visitor who isn't signed in is remembered for **90 days** after the last use. Secrets start with `gwv_` and are stored only as a hash.
- Tokens: `HS256` only, at most **8 KB**, `user_id` and `exp` required, `exp` at most **24 hours** ahead, clocks may differ by **one minute**.
- At most **2** signing secrets. **30** new visitors and **100** wrong secrets or tokens from one network in 15 minutes.
- No cookies under `/widget/`. No secret or token in a log, an error or an answer, except once when it is made.
- `loader.js` stays within 3 KiB and `widget.js` within 25 KiB, gzipped.
- All texts in en, de, fr, he and pt-BR. Commits with `git commit -s`. The migration takes the next free number when it merges, now `0019`.

## Decisions

- **Two answers for a user without a contact.** `GET` never writes one and says `contact: false`. `POST` creates it. So a page load costs no write.
- **Last use** is written at most once an hour, for visitors and signing secrets.
- **The merge is one function with a switch.** `POST /contacts/merge` fills in missing details as before. Signing in doesn't.
- `store` in `internal/contacts` stays the only code that writes a contact, so its locks also cover two tabs at once.
- The limits use the table `sign_in_attempts` and its counters, with keys of their own.

## Review focus

Each has a test in the task named.

- A `user_id` sent as a number, such as `42` or one above 2^53: the same contact as the text with these digits, never rounded (2).
- Someone signs in while their first message is on its way: one contact and no lost conversation (3).
- The visitor's secret in the body belongs to a lead that was merged a moment before: signing in still works (3).
- The page's `userJwt` function fails, never answers, or returns an error page as text: the widget says that it can't tell who it is, and tries again at the next use (5).
- A page opens two tabs before the first message: both end up with one visitor, not two (5).

## Tasks

### Task 1: Storage, signing secrets and their settings

**Files:** create `internal/store/migrations/0019_visitors.sql`, `internal/widgetauth/secrets.go`, `internal/server/visitor_test.go`. Change `internal/audit/audit.go`, `internal/auth/admins.go`, `internal/server/server.go`, `api/own.json` and what is generated from it.

**Produces:** `widgetauth.Service{DB *pgxpool.Pool, Auth *auth.Service}` with `Routes(mux)`.

- [x] Tables `widget_secrets (id bigint identity, secret bytea of at least 32, created_by → users.number ON DELETE SET NULL, created_at, used_at)` and `visitor_sessions (hash bytea primary key, contact_id → contacts ON DELETE CASCADE, created_at, used_at)` with indexes on `contact_id` and `used_at`. Column `conversations.from_widget boolean NOT NULL DEFAULT false`.
- [x] `TestWidgetSecrets`: 401 without a session, 403 for Mei. Ada gets `secret` once from `POST /api/greetwell/1/widget/secrets`, and `GET` has `id`, `createdAt`, `createdBy`, `usedAt` and no secret. A third one gets 409. `DELETE …/{id}` gives 204, then 404. The log has `widget_secret_created` and `widget_secret_deleted` without the secret. Twenty requests at once leave two.
- [x] `/me` says `identity_verification: true` only while there is a secret.
- [x] Build it, run the tests, commit.

### Task 2: Checking tokens and secrets

**Files:** create `internal/widgetauth/token.go`, `token_test.go`, `visitor.go`. Change `internal/auth/limits.go`, `go.mod`.

**Produces:**
- `type Visitor struct { Contact, ExternalID, Name string; User, Blocked bool }`. `Contact` is empty for a user who has none yet.
- `(s *Service) Require(h func(http.ResponseWriter, *http.Request, Visitor) error) http.HandlerFunc`
- `Conversations(alias string, contact int) string`: the condition with the number of the parameter, that the conversation is `from_widget` and the contact is in it. `PublicParts(alias string) string`.
- `(s *auth.Service) Limit(w, r, kind string, most int) error`: counts one from this network, or answers 429 with `Retry-After`.

- [x] `TestToken`, with a fixed clock: accepted are a good token, one signed with the second secret, `iat` 59 seconds ahead, and `user_id` as `42` (gives `"42"`) and `9007199254740993` (the same digits). `token_expired` for `exp` 61 seconds ago. `token_invalid` for: a wrong signature, `alg` `none`, `HS512` and `RS256`, no `exp`, `exp` 24 hours and 2 minutes ahead, `nbf` 2 minutes ahead, `user_id` missing, empty, `1.5`, `true` or of 256 characters, 8193 bytes, and no secret on the server.
- [x] `TestVisitorAccess`: 401 `visitor_unknown` for nothing, a made-up secret, one last used 91 days ago, and one of a contact that was deleted, merged or made a user. 401 also for Ada's session cookie and API token. A visitor's secret gives 401 at `/me` and `/contacts`. Blocked gives 403. A secret used 89 days ago works, and then has a new last use.
- [x] `TestWidgetConversations`: of four conversations of one contact (from the widget, by email, by a teammate, another contact's from the widget), the condition finds one, and of its parts not the note.
- [x] The 101st wrong secret from one network within 15 minutes gets 429, and a right one still works.
- [x] Build it, run the tests, commit.

### Task 3: `/widget/visitor`

**Files:** create `internal/widgetauth/handlers.go`. Change `internal/contacts/contact.go`, `internal/widget/widget.go`, `internal/server/server.go`, `internal/export/export.go`, `api/own.json`.

**Produces:**
- `contacts.NewVisitor(ctx, tx) (id string, err error)`
- `contacts.SignedIn(ctx, tx, externalID string, email, name *string) (id string, err error)`: finds or creates the user, and turns a lead into one.
- `contacts.Merge(ctx, tx, from, into string, fill bool, by audit.Actor) error`, also used by `mergeContact`.
- `widget.Allow(ctx, db, w, r) error`: the check of the origin and its headers, with 404 if the widget is off.

- [x] `TestVisitor`: `POST` without a token gives 201 with `secret`, `GET` then says `{"kind":"anonymous"}`, and there is one lead. `DELETE` gives 204, and `GET` then 401.
- [x] `TestSignedInVisitor`: `GET` says `contact: false` and creates nothing. `POST` creates a user with `external_id`, email and name. A second one with another name changes it, and one without a name leaves it. An email that another contact has makes no link: there are two contacts. A lead with this `external_id` becomes a user and keeps its id.
- [x] `TestVisitorSignsIn`: conversations and notes move. The visitor's email, phone and name don't. The secret stops working, and the log has `contact_merged` from the server. A secret that is unknown, already merged or a user's is ignored, and signing in works. Eight at once make one contact and lose no conversation.
- [x] The tests for `POST /contacts/merge` pass unchanged.
- [x] `TestVisitorOrigins`: with allowed sites, another origin gets 403 for `OPTIONS`, `GET` and `POST`. An allowed one gets its headers, with `Authorization` and `Content-Type`. No answer has `Set-Cookie` or `Access-Control-Allow-Credentials`. A `POST` from another site works here, and is still refused at `/api/greetwell/1/session`.
- [x] The 31st new visitor from one network in 15 minutes gets 429. With the widget off everything is 404.
- [x] The export has `widgetLastUsed`, and neither it nor the server's output has a hash or a secret.
- [x] Build it, run the tests, commit.

### Task 4: Settings

**Files:** create `web/src/admin/WidgetSecrets.vue`. Change `web/src/admin/WidgetSettings.vue`, the log's texts, `web/src/locales/*.json`, `web/mock/*`, `web/e2e/widget.spec.ts`.

- [x] Section "Signed-in users": the list, "Create secret" (off at two, with the reason), a dialog that shows the secret once with a copy button, and "Delete", which asks first and says that tokens signed with it stop working at once.
- [x] Browser test on desktop and phone: create, see it once, reload and not see it, delete. `checkPage` in light and dark, and in Hebrew.
- [x] Type check, unit tests, languages, commit.

### Task 5: The widget

**Files:** create `widget/src/identity.ts`, `widget/test/identity.test.ts`. Change `widget/src/settings.ts`, `widget.ts`, `i18n.ts`, `web/e2e/widget.spec.ts`.

**Produces:** `createIdentity({ baseUrl, userJwt }): Identity` with
`request(path: string, init?: RequestInit): Promise<Response>` (adds who it is, and renews a token once), `begin(): Promise<void>` (makes the identity, for W3 before the first message), `forget(): Promise<void>` and `state: 'none' | 'anonymous' | 'user' | 'unknown'`.

- [x] Unit tests: loading and opening the widget stores nothing. `begin` twice at once, and in two tabs, makes one visitor (`navigator.locks`, and without it the stored secret is read again). `token_expired` calls the function once more and repeats the request once. A function that throws, takes over 10 seconds or returns something that isn't a token gives `unknown`, never `anonymous`, and the next use tries again. `visitor_unknown` deletes the stored secret. A stored secret goes along when a user signs in, and is then deleted. Without `localStorage` it works until the page closes.
- [x] `userJwt` is read from `greetwellSettings`, and `intercom_user_jwt` from `intercomSettings` only with compatibility on. `user_id`, `email` and `user_hash` there change nothing.
- [x] `shutdown` forgets. `boot` and `update` with another `userJwt` start over with that person.
- [x] In the state `unknown`, the widget says so in five languages. The console says why, without the token.
- [x] Browser test: a page on another origin with a token signed by the test, then signed out: no trace of the user in the browser.
- [x] Sizes within the limits, type check, commit.

### Task 6: Guide and finish

**Files:** create `docs/widget-identity.md`. Change `docs/privacy.md`, `docs/backup.md`, `docs/compat/decisions.md` (79 to 82), `CHANGELOG.md`, `README.md`, `NOTICE` or the list of Go licences if `go-jose` isn't in it.

- [x] The guide: setting it up, examples for Node, Go, Python and PHP with only each language's standard library or its usual JWT package, one hour as `exp`, changing a secret without a gap, what to do if one leaks, and moving from Intercom.
- [x] Run each example here that has its language installed, and check its token against the server. Say in the pull request which ones didn't run.
- [x] Review the whole branch against the spec once more, with "can someone see something they shouldn't" first.
- [x] Merge `main`, push, open the pull request with `Closes #19`, and wait for `gate`.
