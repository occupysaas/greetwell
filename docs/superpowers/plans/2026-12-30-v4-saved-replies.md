# V4: Saved replies and mentions, implementation plan

**Goal:** answer common questions with a text that is ready, and ask a colleague for help in a note.

**Architecture:** `internal/replies` keeps saved replies and fills them in on the server. Mentions belong to
notes, so they are in `internal/conversations`. In the app, `web/src/replies` has the page and the picker, and
`web/src/inbox` the suggestions after `@`.

**Spec:** [V4 design](../specs/2026-12-30-v4-saved-replies-design.md)

## Review focus

- Someone else's private reply is read, filled in or changed.
- Filling in shows data of a contact, or a conversation, that someone may not see.
- "Hi {{user.first_name}}," reaches a customer.
- A colleague is mentioned who can't see the conversation, or finds it in the view after losing access.
- A mention, or a reply that was only chosen, goes out as a message.

## Tasks

- [x] **1. Saved replies, server:** the migration with both tables, the permission `write_shared_replies`,
  `internal/replies`, the contract, tests of access, names, limits, fields and filling in.
- [x] **2. Mentions, server:** colleagues who see a conversation, notes with mentions, seen, the view and its
  numbers, redacting, tests with each kind of role.
- [x] **3. Saved replies, app:** the page with two tabs, the form with its menu of fields, the picker in the
  reply form, and refusing to send a field that stayed empty.
- [x] **4. Mentions, app:** suggestions after `@`, the button, names in bold, the view.
- [x] **5. Five languages, the mock server, browser tests, decisions, roadmap.**
