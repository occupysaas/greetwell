# F5: Live updates, implementation plan

**Goal:** open pages follow changes, and show who else is there.

**Architecture:** triggers → `pg_notify` → `live.Hub` on each server → server-sent events → `web/src/live`.

**Spec:** [F5 design](../specs/2026-12-30-f5-live-updates-design.md)

## Review focus

- The page listens before it loads, or loads again after it listens. Otherwise a change in between is lost.
- A list that loads again shows no spinner, and keeps the page someone is on.
- A server that stops doesn't wait for open streams.
- Signing out ends the stream in every tab.

## Tasks

- [x] **1. Server:** `internal/store/migrations/0003_live.sql`, `internal/live/{hub.go,presence.go}`, the contract, `internal/server/live_test.go`.
- [x] **2. Load test:** `internal/live/load_test.go`, only with `GREETWELL_LOAD`.
- [x] **3. Web:** `web/src/live/*`, `refresh` in `useCursorList`, contacts and companies, the mock server, browser tests.
- [x] **4. Documents:** decisions, roadmap, README about poolers and proxies.
