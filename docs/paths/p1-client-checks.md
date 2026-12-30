# P1: Check with Intercom's own client libraries

Issue: [#38](https://github.com/occupysaas/greetwell/issues/38)

- **Area:** Compatible API
- **Size:** Medium
- **Needs:** [V6](v6-tickets.md), [H1](h1-help-center.md), [C2](c2-attributes-tags-segments.md)
- **For 0.1.0:** yes
- **Unblocks:** [P3](p3-rest-of-api.md), [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Run Intercom's published open-source clients against the server, unchanged except for the address.
- List every difference.

## Out of scope

- Clients that need features outside 0.1.0.

## Code areas

- `test/clients`
- `docs/compat`

## Decisions needed

- Which clients and versions.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-p1-client-checks-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-p1-client-checks.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `p1-client-checks`. The pull request says `Closes #38`.
