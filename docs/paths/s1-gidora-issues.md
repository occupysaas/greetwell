# S1: Turn a conversation into a Gidora issue

Issue: [#33](https://github.com/occupysaas/greetwell/issues/33)

- **Area:** Suite
- **Size:** Medium
- **Needs:** [V3](v3-shared-inbox.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Create or link an issue, see its state, and be told when it closes so that the customer can be answered.

## Out of scope

- Copying whole conversations.

## Code areas

- `internal/gidora`

## Decisions needed

- Which customer details may go into an issue.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-s1-gidora-issues-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-s1-gidora-issues.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `s1-gidora-issues`. The pull request says `Closes #33`.
