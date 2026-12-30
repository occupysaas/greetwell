# V2: Teams and assignment

Issue: [#11](https://github.com/occupysaas/greetwell/issues/11)

- **Area:** Conversations
- **Size:** Medium
- **Needs:** [V1](v1-conversations.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [V3](v3-shared-inbox.md), [V6](v6-tickets.md), [V7](v7-response-times.md), [R1](r1-reports.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Assign to a person or team by hand, in turn or by workload, with an away status.

## Out of scope

- Skills.

## Code areas

- `internal/conversations`
- `internal/teams`

## Decisions needed

- What happens to open conversations when someone goes away.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v2-teams-assignment-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v2-teams-assignment.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v2-teams-assignment`. The pull request says `Closes #11`.
