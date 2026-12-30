# V1: Conversations, implementation plan

**Goal:** the 12 operations about conversations, with private notes that can't reach a customer.

**Architecture:** `internal/conversations` with its own tables. What contacts and conversations share moves to `internal/compat` (fields, pages, search) and `internal/richtext` (cleaning HTML).

**Spec:** [V1 design](../specs/2026-12-30-v1-conversations-design.md)

## Review focus

- A note never gets into `customer_parts`, also through merge, redact or a later change of its kind.
- Nothing that a customer wrote runs as code in a teammate's browser, also in a file.
- The server never fetches from a private address, also after a redirect or with a name that resolves to one.
- A contact can't write in someone else's conversation.

## Tasks

- [ ] **1. Shared code:** `internal/compat`, `internal/richtext`, contacts use them. No change in behavior.
- [ ] **2. Tables and operations:** `0004_conversations.sql`, `internal/conversations/*`, the contract, `internal/server/conversations_test.go`.
- [ ] **3. Files:** `internal/files/*`, fetching pictures.
- [ ] **4. Around it:** merge and delete of contacts, live updates, waking snoozed ones, the mock server, documents.
