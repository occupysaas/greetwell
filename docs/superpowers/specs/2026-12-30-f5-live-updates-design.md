# F5: Live updates, design

- **Issue:** [#5](https://github.com/occupysaas/greetwell/issues/5)
- **Status:** Written while the maintainer was away, after "keep going". The decisions are for the maintainer to confirm in the pull request.

## Goal

What a colleague or customer does shows up in open pages within about a second. After a lost connection nothing is missing and nothing shows twice. It works with several servers, and needs nothing but PostgreSQL.

## Approaches

| | Good | Bad |
|---|---|---|
| **Server-sent events, and normal requests to send (chosen)** | Plain HTTP: works with every proxy, and browsers connect again by themselves. No new dependency. | One direction only. With HTTP/1.1 a browser has six connections for a site. |
| WebSocket | Both directions | A library, proxy settings, and its own way to sign in, limit and connect again. We send little: "I'm writing" every 20 seconds. |
| Both | A way out where one is blocked | Two of everything to test |

## Decisions

1. **An event says what changed, not how.** It is `{"kind":"contact","id":"…"}`. The page then asks the API, which checks access. So a private note can't leak through this channel, and events may repeat or arrive in any order.
2. **After each connection the page loads again what it shows** (`{"kind":"resync"}`). So there is no log of events to keep, and no gap: the database is what counts. The cost is some requests after a server restarts, which browsers spread over a few seconds.
3. **The database says what changed.** Triggers call `pg_notify` when a contact, company, link or note is written. No code can forget it, a change that is rolled back is never announced, and each server hears every other one.
4. **One connection for all tabs** of a browser, with Web Locks and a BroadcastChannel. Without HTTPS browsers don't have Web Locks, and each tab has its own.
5. **Who else is here** is a row in an unlogged table that its page renews every 20 seconds and that counts for 45. It says `reading` or `writing`. A page only counts while it can be seen.
6. **Only the web app gets the stream,** not API tokens. Programs get webhooks (P2). The stream ends within 30 seconds after the session does.
7. **A slow browser costs nothing.** What it hasn't taken yet is a set of changes. Above 500 it becomes one `resync`.

## Interface

- `GET /api/greetwell/1/live`: the stream, `text/event-stream`.
- `PUT /api/greetwell/1/presence/{id}` with `{subject: {kind, id}, doing}`: says that I'm here, and answers with the others: `{people: [{id, name, doing}]}`. The page makes up `{id}`.
- `DELETE /api/greetwell/1/presence/{id}`: I left.
- In Vue: `useLive(wanted, then)` and `usePresence(subject, writing)`. In Go: a trigger with `live_changed(kind, column)`, and an entry in `live.Service.Subjects` for what people can be present at.

Contacts and companies use it now: lists and profiles stay current, and a profile shows who else has it open.

## Limits

- PostgreSQL passes on notifications one transaction at a time. That is far above what a support team writes.
- A connection pooler in transaction mode, such as PgBouncer, breaks `LISTEN`. The server tries it at the start and says so in the log. Pages still work, but only change when loaded.
- Every teammate hears that a contact changed, by id. A1 decides whether that is too much.

## Out of scope

- Visitors. W3 gives them a stream of their own that only has their conversations. It can use the same hub.
- Who is online at all, and being away: V2.
- Notifications: N1.

## Tests

- Changes reach another server; a change that is rolled back doesn't; a lost database connection ends in `resync`.
- Nobody without a session gets the stream, and it ends when the session does.
- Presence: only for what you may see, gone after leaving, one entry for two tabs.
- In a browser: a colleague's change shows without loading the page, and doesn't disturb what someone is typing.
- A load test with thousands of connections. It runs only by hand, because CI has no tests that measure time.
