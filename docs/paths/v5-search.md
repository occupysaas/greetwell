# V5: Conversation search

Issue: [#14](https://github.com/occupysaas/greetwell/issues/14)

- **Area:** Conversations
- **Size:** Medium
- **Needs:** [V1](v1-conversations.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Search text and filters across years of conversations, limited to what the reader may see.

## Out of scope

- Search by meaning.

## Code areas

- `internal/search`

## Decisions needed

- Whether PostgreSQL search is enough, measured with a million messages.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v5-search-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v5-search.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v5-search`. The pull request says `Closes #14`.
