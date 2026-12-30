# C2: Attributes, tags and segments

Issue: [#7](https://github.com/occupysaas/greetwell/issues/7)

- **Area:** People
- **Size:** Medium
- **Needs:** [C1](c1-contacts-companies.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [V8](v8-rules.md), [S2](s2-salescompel-contacts.md), [I1](i1-import-intercom.md), [P1](p1-client-checks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Custom attributes, tags and saved segments that work in lists, the API and rules.

## Out of scope

- Bulk campaigns.

## Code areas

- `internal/contacts`
- `web/src/contacts`

## Decisions needed

- How large segments are kept up to date.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-c2-attributes-tags-segments-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-c2-attributes-tags-segments.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `c2-attributes-tags-segments`. The pull request says `Closes #7`.
