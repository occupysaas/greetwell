# N1: Notifications, implementation plan

**Goal:** a teammate hears within seconds what needs them, and gets one email if they don't look.

**Architecture:** `internal/notifications` decides who hears what, keeps the list and sends the emails.
`internal/conversations` collects what happened in a transaction and hands it over once, in `talk.store` and when a
conversation begins. The live stream carries only "you have news". In the app, `web/src/notifications` has the bell,
the page, the settings and the pop-ups.

**Spec:** [N1 design](../specs/2026-12-30-n1-notifications-design.md)

## Decisions

- One unread row for each person, conversation and kind, by a partial unique index. `INSERT … ON CONFLICT` moves it up.
- `alert` says whether pop-ups and email may show it. It is false for "List only" and while away. `email_at` is when to
  send, `emailed` that it was claimed once. A row that was emailed gets no second email while it is unread.
- `Tell(ctx, tx, News)` runs with the conversation locked. The email worker never waits for a notification's lock
  (`SKIP LOCKED`), so the two can't block each other.
- The worker claims first and sends then: nothing goes out twice, even with several servers.

## Review focus

- News about a conversation that someone can't see, or can't see any more, in the list, the number or an email.
- The text of a message or note in an email, pop-up or live event.
- Ten messages become ten emails, or a mail server that is down makes a storm or loses everything.
- Someone returns from being away, and hears nothing about new messages because an old one is unread.
- Two tabs show two pop-ups, or a pop-up shows while someone reads the page.

## Tasks

- [x] **1. Server, list:** the migration, `Tell`, the hook in conversations, the operations, seen, the live kind for one
  person, the contract, tests for each kind and each role.
- [x] **2. Server, email:** a list of links in `internal/mail`, the worker, retries, languages, tests with a mail server
  of the test and a set clock.
- [x] **3. App:** the bell, the page, the settings on the Account page, pop-ups, the language in the account.
- [x] **4. Five languages, the mock server, browser tests, decisions, roadmap, NOTICE.**
