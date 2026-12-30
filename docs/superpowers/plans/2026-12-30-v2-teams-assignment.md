# V2: Teams and assignment, implementation plan

**Goal:** teams that share out conversations, and an away status.

**Architecture:** `internal/teams` keeps teams and picks who is next. `internal/conversations` asks it in the same transaction. The rule about who sees what moves to one SQL condition in `internal/access`.

**Spec:** [V2 design](../specs/2026-12-30-v2-teams-assignment-design.md)

## Review focus

- Two conversations at once go to the same person, or over the limit.
- A conversation is lost: with someone who can't see it, or waiting forever.
- Someone sees a conversation of another team.

## Tasks

- [x] **1. Teams and away:** `0006_teams.sql`, `internal/teams`, the three operations of the compatible API, our own to manage teams.
- [x] **2. Assignment:** to a team, sharing out, waiting, handing over, `team_assignee_id` in answers and search, the new choice for roles.
- [x] **3. Pages:** the tab Teams, the away status, five languages, the mock server, browser tests.
