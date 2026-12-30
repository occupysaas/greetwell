# V7: Office hours and response targets, implementation plan

**Goal:** everyone sees which conversation is due next in office time, and somebody hears of it in time.

**Architecture:** `internal/sla` calculates with office hours, keeps the settings and the clocks, and doesn't know
conversations. `internal/conversations` tells it in `talk.store` and `start` what happened, and stores the earliest due
time in `conversations.due_at` for sorting. The task that wakes snoozed conversations also warns. In the app,
`web/src/admin` gets the settings and `web/src/inbox/clocks.ts` the words for clocks.

**Spec:** [V7 design](../specs/2026-12-30-v7-response-times-design.md)

## Decisions

- `sla.Follow(ctx, tx, Happened) (due *time.Time, err error)` is the only way clocks change, except for warnings. The
  conversation is locked.
- A clock has the time used, when it runs since, when it warns and when it ends. Paused: only the time used. Its hours and
  targets are a copy, with where they came from (`standard` or a team's id), so a move between teams that both use
  the standard changes nothing.
- **A conversation often begins without a team and gets one a minute later.** So a clock is kept also without a target, and
  isn't shown. If the conversation then goes to a team that has one, the time since the customer wrote counts.
- A missed clock doesn't pause and doesn't change with the team. It ends when it is answered or closed.
- A conversation's clocks since the last closing are one round (`round_ended_at IS NULL`). The app shows the
  newest round. `sla_applied` is about all, as in the description.
- The due time of a paused clock isn't known, so it has none and sorts last.

## Review focus

- A weekend, a holiday or a change of the clocks counts as office time, or a night counts twice.
- A conversation that moves to a team never gets a clock, or gets one that is missed at once because of a pause.
- Two servers warn twice, or a warning goes to someone who can't see the conversation, or after the answer.
- Changing the settings changes clocks that run.
- Settings that can't be reached (one minute a week) hang the server.

## Tasks

- [x] **1. Calculating:** `internal/sla/schedule.go` from Servidora with its tests, `clock.go` with a test for each row
  of the spec's tables, with set times.
- [x] **2. Server:** the migration, the settings and their operations, `Follow`, the hook in conversations, warnings and the
  notification kind `due`, `sort=due`, clocks in the inbox, `sla_applied`, the contract, tests with each role.
- [x] **3. App:** the tab and the dialog, clocks in the inbox and in a conversation, the order, the setting.
- [x] **4. Five languages, the mock server, browser tests, decisions, roadmap, NOTICE.**
