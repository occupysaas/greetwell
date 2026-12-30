# S2: Contacts from SalesCompel

Issue: [#34](https://github.com/occupysaas/greetwell/issues/34)

- **Area:** Suite
- **Size:** Large
- **Needs:** [C2](c2-attributes-tags-segments.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Match contacts and companies, show the account beside the conversation, and choose which side owns each field.

## Out of scope

- Sales pipeline.

## Code areas

- `internal/salescompel`

## Decisions needed

- What happens when both sides changed.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-s2-salescompel-contacts-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-s2-salescompel-contacts.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `s2-salescompel-contacts`. The pull request says `Closes #34`.
