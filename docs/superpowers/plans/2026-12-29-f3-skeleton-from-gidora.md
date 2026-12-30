# F3 Server and app skeleton: plan

**Goal:** start Greetwell with Docker Compose, sign in and see an empty app.
**Spec:** [the design](../specs/2026-12-29-f3-skeleton-from-gidora-design.md).
**How:** one session builds it, tasks in order. The maintainer approved going from the spec straight
to a pull request.

## Constraints

- Settings `GREETWELL_...`, own API `/api/greetwell/1`, web app under `/app/`.
- One migration. PostgreSQL 18. Every message in all five languages.
- No code that only a later item would use, except the form components that the spec names.

## 1. Copy

- [x] The code of SereneHR at `750ecf5`, renamed, without its docs and rules, with `FormDialog`,
  `PickSeveral`, `FileInput`, `AppDialog` and `AppIcon` from `0852e45`. `NOTICE` names the commits.
- [x] CI runs for each pull request. The steps for generated code wait for F4.

## 2. Addresses

Tests first, in `internal/server/server_test.go`:

- [x] `/` and `/app` lead to `/app/`. `/app/some/page` opens the app. `/app/assets/...` is cached for good.
- [x] `/contacts`, `/widget/x`, `/help/x`, `/assets/x` and `/api/v1/nothing` answer 404 in JSON.
- [x] Single sign-on comes back to `/app/`, or to `/app/sign-in` with a problem.

Then `auth.AppPath = "/app"` in Go and `base: '/app/'` in Vite, which the router reads.

## 3. Locking someone out

Tests first, in `cmd/greetwell/main_test.go` and `internal/server/api_test.go`:

- [x] `deactivate-user` ends sessions and tokens. `activate-user` lets someone sign in again.
- [x] The last active administrator can't be deactivated.
- [x] `set-password -revoke-tokens` also ends API tokens.
- [x] Over HTTP, a session and a token stop working at once, and the password is refused.

From Sophidora at `8f630d0`: `auth.SetActive(ctx, db, email, active) error` and
`auth.SetPassword(ctx, db, email, password, revoke) (tokens int, err error)`.

## 4. Documents

- [x] `README.md`: how to start and add the first account. `CONTRIBUTING.md`: how to run a part of the
  tests. `AGENTS.md` and `SECURITY.md` match what exists.

## 5. Checks

- [x] Go, web, browser and image checks here, then CI on the pull request.
