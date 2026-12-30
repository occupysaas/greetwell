# I1: Import from an Intercom account

Issue: [#36](https://github.com/occupysaas/greetwell/issues/36)

- **Area:** Moving from Intercom
- **Size:** Large
- **Needs:** [C2](c2-attributes-tags-segments.md), [V6](v6-tickets.md), [H1](h1-help-center.md)
- **For 0.1.0:** yes
- **Unblocks:** [I2](i2-real-import-check.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Read with a token that the customer makes, report first, then copy contacts, companies, tags, conversations, tickets and articles.
- Respect limits and continue after a stop. Never store the token after the import.

## Out of scope

- Campaigns and product tours.

## Code areas

- `internal/imports`
- `web/src/imports`

## Decisions needed

- How far back conversations are copied.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-i1-import-intercom-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-i1-import-intercom.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `i1-import-intercom`. The pull request says `Closes #36`.
