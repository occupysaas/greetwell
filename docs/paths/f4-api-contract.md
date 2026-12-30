# F4: API contract and mock server

Issue: [#4](https://github.com/occupysaas/greetwell/issues/4)

- **Area:** Foundation
- **Size:** Large
- **Needs:** [F3](f3-skeleton-from-gidora.md)
- **For 0.1.0:** yes
- **Unblocks:** [F5](f5-live-updates.md), [C1](c1-contacts-companies.md), [W1](w1-widget-shell.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Take the operations that 0.1.0 needs from Intercom's MIT-licensed `descriptions/2.19/api.intercom.io.yaml`, with a script as in Gidora.
- Record the commit, the source of each operation, and the MIT notice.
- Answer to the version header that clients send.
- Our own operations under a path of our own, for the widget and for administration.
- Generated Go and TypeScript types, and a mock server with made-up people.

## Out of scope

- Working endpoints.

## Code areas

- `api/`
- `internal/api`
- `web/src/api`
- `web/mock`
- NOTICE

## Decisions needed

- Which of the 291 operations are in 0.1.0.
- Whether to serve one API version or several.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-f4-api-contract-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-f4-api-contract.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `f4-api-contract`. The pull request says `Closes #4`.
