# W2: Visitor identity

Issue: [#19](https://github.com/occupysaas/greetwell/issues/19)

- **Area:** Website widget
- **Size:** Large
- **Needs:** [C1](c1-contacts-companies.md), [W1](w1-widget-shell.md)
- **For 0.1.0:** yes
- **Unblocks:** [W3](w3-widget-conversations.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Anonymous visitors, and signed-in users confirmed by a token that the customer's server signs.
- Without a valid token, nobody can read another person's conversations.
- Work within browser limits on third-party storage.

## Out of scope

- Tracking across sites.

## Code areas

- `internal/widgetauth`
- `widget/`

## Decisions needed

- How long a visitor is remembered.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-w2-visitor-identity-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-w2-visitor-identity.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `w2-visitor-identity`. The pull request says `Closes #19`.
