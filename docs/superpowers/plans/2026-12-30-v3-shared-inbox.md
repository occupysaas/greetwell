# V3: Shared inbox, implementation plan

**Goal:** a page where a team reads, answers and hands on conversations.

**Architecture:** `internal/conversations/inbox.go` answers with small rows for lists, because the compatible API has neither names nor the last message there. `web/src/inbox` has the page. The filter is in the address, so a view is only a link.

**Spec:** [V3 design](../specs/2026-12-30-v3-shared-inbox-design.md)

## Review focus

- A note is sent as a reply.
- A row, count or name from a conversation that someone may not see.
- A message changes the page around it, or runs something.
- What someone typed is lost when the list or the conversation loads again.
- A key does something while someone types.

## Tasks

- [ ] **1. API:** `0007_inbox.sql`, `inbox.go`, the contract, tests.
- [ ] **2. Reading:** the page, views, list, conversation, message texts.
- [ ] **3. Answering:** replies, notes, files, assign, snooze, close, presence.
- [ ] **4. Keyboard, saved views, five languages, the mock server, browser tests.**
