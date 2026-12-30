# V6: Tickets

Issue: [#15](https://github.com/occupysaas/greetwell/issues/15)

- **Area:** Conversations
- **Size:** Large
- **Needs:** [V2](v2-teams-assignment.md)
- **For 0.1.0:** yes
- **Unblocks:** [V8](v8-rules.md), [I1](i1-import-intercom.md), [P1](p1-client-checks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Ticket types with their own fields and states, made from a conversation or on their own, on the compatible API.
- Reuse Servidora's ticket ideas where they fit.

## Out of scope

- Customer portal.

## Code areas

- `internal/tickets`
- `web/src/tickets`

## Decisions needed

- What customers see when a ticket changes.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v6-tickets-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v6-tickets.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v6-tickets`. The pull request says `Closes #15`.
