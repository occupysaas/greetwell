# A1: Roles and access

Issue: [#8](https://github.com/occupysaas/greetwell/issues/8)

- **Area:** Access and privacy
- **Size:** Large
- **Needs:** [C1](c1-contacts-companies.md)
- **For 0.1.0:** yes
- **Unblocks:** [C2](c2-attributes-tags-segments.md), [A2](a2-privacy-log.md), [V2](v2-teams-assignment.md), [V5](v5-search.md), [H1](h1-help-center.md), [N1](n1-notifications.md), [P2](p2-webhooks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Roles for administrators and members, and custom ones.
- One place that decides access to conversations, contacts and files. The API, live updates, search, exports and email all use it.
- Tests with someone who isn't allowed, for every read path.

## Out of scope

- Approval steps.

## Code areas

- `internal/access`
- `web/src/admin`

## Decisions needed

- Whether members see every conversation or only their team's by default.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-a1-roles-access-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-a1-roles-access.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `a1-roles-access`. The pull request says `Closes #8`.
