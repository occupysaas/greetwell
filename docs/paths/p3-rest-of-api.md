# P3: The rest of the API

Issue: [#40](https://github.com/occupysaas/greetwell/issues/40)

- **Area:** Compatible API
- **Size:** Large
- **Needs:** [P1](p1-client-checks.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Split the remaining operations into items of their own, by group and demand.

## Out of scope

- Calls to Intercom's own AI agent.

## Code areas

- `api/`

## Decisions needed

- Which groups we will never support.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-p3-rest-of-api-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-p3-rest-of-api.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `p3-rest-of-api`. The pull request says `Closes #40`.
