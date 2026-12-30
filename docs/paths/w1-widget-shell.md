# W1: Widget for websites

Issue: [#18](https://github.com/occupysaas/greetwell/issues/18)

- **Area:** Website widget
- **Size:** Large
- **Needs:** [F4](f4-api-contract.md)
- **For 0.1.0:** yes
- **Unblocks:** [W2](w2-visitor-identity.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- One script tag that loads fast, works on any site, and can't be broken by the site's styles or break them.
- Colors, position, greeting and languages.
- Works by keyboard, with screen readers and on phones.

## Out of scope

- Live conversations (W3).

## Code areas

- `widget/`
- `web/src/admin`

## Decisions needed

- The largest download size we accept.
- Whether to accept the settings that sites already use for Intercom's widget.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-w1-widget-shell-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-w1-widget-shell.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `w1-widget-shell`. The pull request says `Closes #18`.
