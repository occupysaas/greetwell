# R2: Customer ratings

Issue: [#32](https://github.com/occupysaas/greetwell/issues/32)

- **Area:** Notifications and reports
- **Size:** Small
- **Needs:** [V3](v3-shared-inbox.md), [R1](r1-reports.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Ask for a rating after a conversation closes, and report it.

## Out of scope

- Long surveys.

## Code areas

- `internal/ratings`

## Decisions needed

- When a rating can be changed.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r2-satisfaction-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r2-satisfaction.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r2-satisfaction`. The pull request says `Closes #32`.
