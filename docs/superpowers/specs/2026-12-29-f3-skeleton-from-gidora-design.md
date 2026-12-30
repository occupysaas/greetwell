# F3: Server and app skeleton

Status: approved by the maintainer (2026-12-29). Issue: [#3](https://github.com/occupysaas/greetwell/issues/3).

## Goal

Start Greetwell with Docker Compose, sign in and see an empty app, on a foundation that every
later item builds on.

## Approaches

- **Copy Gidora and delete the issue tracker.** Its hundred migrations and Jira error format
  would stay. Servidora already did the trimming.
- **Copy SereneHR's skeleton, then the later fixes to shared code (chosen).** It is Gidora's
  foundation, trimmed by Servidora and improved by Sophidora and SereneHR. One fresh migration.
- **Copy SereneHR as it is now and delete HR.** Brings every fix, but also its employees,
  time off and access by field, which reach into most packages.

## Sources

| What | From | Commit |
|---|---|---|
| Skeleton | SereneHR | `750ecf563f5c56d84c3ed3c9e7fe724b8eec46ed` |
| Later shared code: `FormDialog`, `PickSeveral`, `FileInput`, CI for each pull request | SereneHR | `0852e45fecd2955193149cc92686edd532fe1326` |
| Deactivating an account, ending API tokens with a new password | Sophidora | `8f630d0a132a40d9558509ee06494a1fedf9ddb1` |

Sophidora's fix for an encoded slash at the end of an address isn't needed: nothing here removes
slashes. F4 needs it if it accepts addresses with one more slash. Paging and reading requests are
already in the skeleton. The later helpers for them come with the first item that uses them.

SereneHR doesn't have the fixes in the last row yet. That is its own follow-up.
`NOTICE` records these commits and the chain back to Gidora.

## Which packages come across

| Now | Waits for |
|---|---|
| `internal/store`: migrations in one transaction, a database for each test | |
| `internal/auth`: passwords, sessions, API tokens, limits on wrong passwords, one OpenID Connect provider | |
| `internal/mail`: SMTP with a password or OAuth, translated messages | |
| `internal/server`, `internal/httpapi`: health check, security headers, JSON errors | |
| `web/`: theme, dialogs, tabs, forms, pagers, sign-in, account page | |
| CI: Go, web, browser and image jobs, `gate`, sign-off, weekly security check | |
| | Files and S3 storage: V1 |
| | Groups: V2, as teams. Roles: A1 |
| | The API contract, generated types and mock server: F4 |
| | The log of who changed what: A2 |
| | Releases: L1 |

The brief lists groups and files here. They wait because nothing uses them yet, and V1 and V2
decide their shape.

### Servidora's ticket code

None now. Its tickets are rows of a table engine (`records`, `tables`) that Greetwell doesn't
want. These parts depend on nothing else in Servidora and are worth copying later, seen at `4bbb8d756e5782482bfa6dd1aa7f5e334471ee71`:

- `internal/sla/calc.go` and `schedule.go`: working hours and targets, for V7.
- `internal/inbound/loop.go` and `verify.go`: stopping email loops and checking senders, for E1.
  `parse.go` needs only its link to the journal cut.

## Addresses

Intercom's API is at the root: `/contacts`, `/conversations`, `/tickets`, `/articles`. In the
sibling projects the web app has the root, so pages with the same names would collide.
Changing addresses after people have bookmarked them is hard, so F3 divides them now:

| Address | What |
|---|---|
| `/app/...` | The web app and its built files. `/` leads there |
| `/api/greetwell/1/...` | Greetwell's own API |
| `/healthz` | Health check |
| `/widget/...`, `/help/...` | Kept free for W1 and H1. 404 for now |
| Everything else | 404 in JSON. F4 can put the compatible API here, or on a name of its own |

Unknown API paths never answer with the web app.

## Choices

- **Accounts here are the support team.** The table stays `users`, as in the siblings, so that
  fixes can be copied. Customers are contacts (C1) in their own table, and never sign in here.
- **Everyone who can sign in sees the same empty app.** There is only `administrator` or not until A1.
- **Accounts are added on the command line,** as in the siblings: add, set a password, deactivate and
  activate. The last active administrator can't be deactivated.
- **Five languages:** English, German, French, Brazilian Portuguese and Hebrew. Hebrew keeps
  right-to-left pages honest.
- **Settings are named `GREETWELL_...`.**
- **Pages can't be framed and other sites can't act for someone.** W1 makes its own exception for
  the widget, and only under `/widget`.
- **CI runs for each pull request from the start.** SereneHR's whole run takes about three
  minutes on `main` when runners are free.

## Checks

- The copied tests: sessions, tokens, requests from other sites, limits on wrong passwords and
  forged provider answers.
- New: a deactivated person's session and tokens stop working, `/contacts` answers 404 in JSON,
  `/` leads to `/app/`, and `/app/anything` opens the app.
- Browser tests on a desktop and a phone, in English, German and Hebrew, light and dark: signing in
  and out, accessibility, alignment, and nothing wider than the window.
- The image, built, started with `compose.yaml`, signed in to and restarted.
- No name of a sibling product or its field is left outside `NOTICE`, docs and comments that name a source.

## Out of scope

Conversations, contacts, the widget, the compatible API and releases.

## Done when

All of the above is green in CI, `README.md` says how to start Greetwell and add the first account,
and `CONTRIBUTING.md` says how to run a part of the tests.
