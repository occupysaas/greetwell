# W4: Limits and spam checks

Issue: [#21](https://github.com/occupysaas/greetwell/issues/21)

- **Area:** Website widget
- **Size:** Medium
- **Needs:** [W3](w3-widget-conversations.md)
- **For 0.1.0:** yes
- **Unblocks:** [I2](i2-real-import-check.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Limits by address and visitor, allowed sites, file checks and blocking.
- No puzzles that shut out people who use assistive programs.

## Out of scope

- Paid spam services.

## Code areas

- `internal/widget`

## Decisions needed

- What happens to a blocked visitor's message.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-w4-widget-abuse-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-w4-widget-abuse.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `w4-widget-abuse`. The pull request says `Closes #21`.
