# C1: Contacts and companies

Issue: [#6](https://github.com/occupysaas/greetwell/issues/6)

- **Area:** People
- **Size:** Large
- **Needs:** [F4](f4-api-contract.md)
- **For 0.1.0:** yes
- **Unblocks:** [C2](c2-attributes-tags-segments.md), [A1](a1-roles-access.md), [V1](v1-conversations.md), [W2](w2-visitor-identity.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Leads, users and companies, with merge and search, on the compatible API.
- A profile beside every conversation.

## Out of scope

- Custom attributes (C2).

## Code areas

- `internal/contacts`
- `web/src/contacts`

## Decisions needed

- When a lead and a user are the same person.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-c1-contacts-companies-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-c1-contacts-companies.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `c1-contacts-companies`. The pull request says `Closes #6`.
