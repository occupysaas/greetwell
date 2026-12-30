# V8: Automatic rules

Issue: [#17](https://github.com/occupysaas/greetwell/issues/17)

- **Area:** Conversations
- **Size:** Large
- **Needs:** [V6](v6-tickets.md), [C2](c2-attributes-tags-segments.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- When something happens and conditions match, assign, tag, reply or change state.
- Show why a rule ran. Stop loops.

## Out of scope

- A drawing editor.

## Code areas

- `internal/rules`
- `web/src/admin`

## Decisions needed

- The first triggers and actions.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v8-rules-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v8-rules.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v8-rules`. The pull request says `Closes #17`.
