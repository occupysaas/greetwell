# V7: Office hours and response targets

Issue: [#16](https://github.com/occupysaas/greetwell/issues/16)

- **Area:** Conversations
- **Size:** Medium
- **Needs:** [V2](v2-teams-assignment.md), [N1](n1-notifications.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Office hours by team, and targets for first reply, next reply and closing.
- Warn before a target is missed.

## Out of scope

- Contract terms.

## Code areas

- `internal/sla`

## Decisions needed

- What pauses a clock.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v7-response-times-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v7-response-times.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v7-response-times`. The pull request says `Closes #16`.
